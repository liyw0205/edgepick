package jobs

import (
	"fmt"
	"github.com/liyw0205/edgepick/internal/model"
)

type PublicationItem struct {
	SubscriptionID string                        `json:"subscriptionId"`
	Name           string                        `json:"name"`
	State          string                        `json:"state"`
	PublicationID  string                        `json:"publicationId,omitempty"`
	Error          string                        `json:"error,omitempty"`
	Report         *model.PublicationDiagnostics `json:"report,omitempty"`
}

func clonePublicationItems(items []PublicationItem) []PublicationItem {
	out := append([]PublicationItem{}, items...)
	for i := range out {
		out[i].Report = out[i].Report.Clone()
	}
	return out
}

type Publication struct {
	State string            `json:"state"`
	Items []PublicationItem `json:"items"`
}

func (p *Publication) complete() error {
	succeeded := 0
	for _, item := range p.Items {
		if item.State == "succeeded" {
			succeeded++
		}
	}
	p.State = "failed"
	if len(p.Items) == 0 {
		return fmt.Errorf("IP results saved; no matching subscriptions to publish")
	}
	if succeeded == len(p.Items) {
		p.State = "succeeded"
		return nil
	}
	if succeeded > 0 {
		p.State = "partial"
	}
	return fmt.Errorf("IP results saved; subscriptions published %d/%d; see publication items for details", succeeded, len(p.Items))
}

func (p *Publication) interrupt() {
	if p.State != "pending" && p.State != "running" {
		return
	}
	p.State = "interrupted"
	for i := range p.Items {
		switch p.Items[i].State {
		case "running":
			p.Items[i].State = "interrupted"
			p.Items[i].Error = "service stopped before publication outcome was recorded"
		case "pending":
			p.Items[i].State = "not_run"
		}
	}
}
