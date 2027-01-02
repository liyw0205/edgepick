package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/liyw0205/edgepick/internal/jobs"
	"github.com/liyw0205/edgepick/internal/scheduler"
	"github.com/liyw0205/edgepick/internal/service"
	"github.com/liyw0205/edgepick/internal/store"
)

func operation(dir string, args []string) error {
	if len(args) < 1 {
		return errors.New("missing command")
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	profile := f.String("profile", "official", "official | relay")
	format := f.String("format", "txt", "txt | csv | json")
	runID := f.String("run", "", "saved result run ID")
	endpoints := f.String("endpoints", "", "comma-separated scheme://IP:port endpoints for retest")
	resultRegion := f.String("region", "", "result region name or colo")
	maxLatency := f.Float64("max-latency", 0, "maximum latency in ms (0 disables)")
	metric := f.String("metric", "tcpMeanMs", "result latency metric")
	family := f.String("family", "", "result address family")
	scheme := f.String("scheme", "", "result scheme")
	port := f.String("port", "", "result port")
	publish := f.Bool("publish", false, "publish subscriptions after optimization")
	forceVerify := f.Bool("force-verify", false, "ignore cached WS verdicts when generating a subscription")
	asJSON := f.Bool("json", false, "JSON output")
	detach := f.Bool("detach", false, "return after starting task")
	base := f.String("base-url", "", "public HTTP(S) origin")
	interval := f.Int("interval", 360, "schedule interval in minutes")
	daily := f.String("daily", "", "HH:MM")
	cron := f.String("cron", "", "five-field cron")
	zone := f.String("timezone", "UTC", "IANA timezone")
	name := f.String("name", "EdgePick", "schedule name")
	rest := args[1:]
	action := ""
	id := ""
	if args[0] == "subscriptions" || args[0] == "schedule" {
		if len(rest) == 0 {
			return errors.New("missing subcommand")
		}
		action = rest[0]
		rest = rest[1:]
		if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			id = rest[0]
			rest = rest[1:]
		}
	}
	if err := f.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	c, err := service.Start(dir)
	if err != nil {
		return err
	}
	switch args[0] {
	case "optimize", "retest", "resume-download":
		config, err := c.Request("GET", "/api/config", nil)
		if err != nil {
			return err
		}
		var cfg struct {
			Revision int64 `json:"revision"`
		}
		if err = json.Unmarshal(config, &cfg); err != nil {
			return err
		}
		request := map[string]any{"profileId": *profile, "configRevision": cfg.Revision, "publishSubscriptions": *publish}
		if args[0] == "resume-download" {
			if *runID == "" {
				return errors.New("resume-download requires --run TASK_ID")
			}
			request["resumeDownloadJobId"] = *runID
		}
		if args[0] == "retest" {
			if *runID == "" || strings.TrimSpace(*endpoints) == "" {
				return errors.New("retest requires --run ID and --endpoints scheme://IP:port,...")
			}
			keys := strings.Split(*endpoints, ",")
			for i := range keys {
				keys[i] = strings.TrimSpace(keys[i])
			}
			request["retest"] = map[string]any{"runId": *runID, "endpoints": keys}
		}
		data, err := c.Request("POST", "/api/jobs", request)
		if err != nil {
			return err
		}
		var job jobs.Job
		if err = json.Unmarshal(data, &job); err != nil {
			return err
		}
		if *detach {
			pretty(data)
			return nil
		}
		interrupt := make(chan os.Signal, 1)
		signal.Notify(interrupt, os.Interrupt)
		defer signal.Stop(interrupt)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-interrupt:
				_, err = c.Request("POST", "/api/jobs/"+job.ID+"/cancel", nil)
				if err != nil {
					return err
				}
				return errors.New("optimization cancelled")
			case <-ticker.C:
				data, err = c.Request("GET", "/api/jobs/"+job.ID, nil)
				if err != nil {
					return err
				}
				if err = json.Unmarshal(data, &job); err != nil {
					return err
				}
				if !*asJSON {
					if job.Stage == "download" && job.Download != nil {
						fmt.Fprintf(os.Stderr, "\rdownload %s  %d/%d  passed %d  %.3f MiB  %.1fs   ", job.Download.Stage, len(job.Download.Items), job.Download.Selected, job.Download.Passed, float64(job.Download.Bytes)/(1<<20), job.Download.ElapsedMs/1000)
					} else {
						fmt.Fprintf(os.Stderr, "\r%s  %d/%d  passed %d   ", job.Stage, job.Progress.Done, job.Progress.Total, job.Progress.Passed)
					}
				}
				if job.State != "running" {
					if !*asJSON {
						fmt.Fprintln(os.Stderr)
					}
					pretty(data)
					if job.State != "succeeded" {
						if job.Error != "" {
							return errors.New(job.Error)
						}
						return fmt.Errorf("optimization ended with state %s", job.State)
					}
					return nil
				}
			}
		}
	case "results":
		query := url.Values{"profile": {*profile}, "format": {*format}, "run": {*runID}, "region": {*resultRegion}, "maxLatencyMs": {fmt.Sprint(*maxLatency)}, "metric": {*metric}, "family": {*family}, "scheme": {*scheme}, "port": {*port}}
		data, err := c.Request("GET", "/api/results/export?"+query.Encode(), nil)
		if err == nil {
			_, err = os.Stdout.Write(data)
		}
		return err
	case "subscriptions":
		if id == "" {
			id = *profile
		}
		switch action {
		case "generate":
			request := map[string]any{"forceVerify": *forceVerify}
			data, err := c.Request("POST", "/api/subscriptions/"+url.PathEscape(id)+"/generate", request)
			if err == nil {
				pretty(data)
			}
			return err
		case "urls":
			if *base == "" {
				*base = "http://" + c.Instance.Address
			}
			data, err := c.Request("POST", "/api/subscriptions/"+url.PathEscape(id)+"/links", map[string]string{"baseUrl": *base})
			if err == nil {
				pretty(data)
			}
			return err
		}
		return errors.New("usage: subscriptions generate|urls [ID] [--base-url URL]")
	case "schedule":
		switch action {
		case "run":
			if id == "" {
				return errors.New("schedule ID required")
			}
			data, err := c.Request("POST", "/api/schedules/"+url.PathEscape(id)+"/run", nil)
			if err == nil {
				pretty(data)
			}
			return err
		case "list":
			data, err := c.Request("GET", "/api/schedules", nil)
			if err == nil {
				pretty(data)
			}
			return err
		case "add":
			if id == "" {
				id = "schedule-" + store.Secret()[:12]
			}
			item := scheduler.Schedule{ID: id, Name: *name, Enabled: true, ProfileID: *profile, Publish: *publish, Kind: "interval", IntervalMinutes: *interval, Timezone: *zone}
			if *daily != "" {
				item.Kind = "daily"
				item.Time = *daily
			}
			if *cron != "" {
				item.Kind = "cron"
				item.Cron = *cron
			}
			data, err := c.Request("POST", "/api/schedules", item)
			if err == nil {
				pretty(data)
			}
			return err
		case "enable", "disable", "remove":
			if id == "" {
				return errors.New("schedule ID required")
			}
			if action == "remove" {
				_, err := c.Request("DELETE", "/api/schedules/"+url.PathEscape(id), nil)
				return err
			}
			data, err := c.Request("GET", "/api/schedules", nil)
			if err != nil {
				return err
			}
			var list struct {
				Items []scheduler.Schedule `json:"items"`
			}
			if err = json.Unmarshal(data, &list); err != nil {
				return err
			}
			for _, s := range list.Items {
				if s.ID == id {
					s.Enabled = action == "enable"
					data, err = c.Request("PATCH", "/api/schedules/"+url.PathEscape(id), s)
					if err == nil {
						pretty(data)
					}
					return err
				}
			}
			return errors.New("schedule not found")
		}
	}
	return errors.New("unsupported operation")
}
