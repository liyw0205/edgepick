package source

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"math/rand"
	"net"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/liyw0205/edgepick/internal/config"
	"github.com/liyw0205/edgepick/internal/model"
)

type Diagnostic struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}
type Parsed struct {
	Candidates  []model.Candidate `json:"candidates"`
	Diagnostics []Diagnostic      `json:"diagnostics"`
	GeneratedAt string            `json:"generatedAt,omitempty"`
	Report      *FetchReport      `json:"report,omitempty"`
	Matched     int               `json:"-"` // unique matched endpoints before source sampling
}

var (
	ErrInvalidResponse      = errors.New("source response is invalid")
	ErrNoMatchingCandidates = errors.New("来源中没有符合所选地址族和端口的候选，请调整连接目标或更换来源")
)

func allowsFamily(ip netip.Addr, family string) bool {
	return family == "dual" || family == "ipv4" && ip.Is4() || family == "ipv6" && ip.Is6()
}
func selectedPorts(p config.Profile) map[int]string {
	m := map[int]string{}
	for _, n := range p.HTTPPorts {
		m[n] = "http"
	}
	for _, n := range p.HTTPSPorts {
		m[n] = "https"
	}
	return m
}

func Parse(content []byte, s config.Source, p config.Profile, limit int, seed int64) (Parsed, error) {
	return parse(content, s, p, limit, 0, seed)
}

func parse(content []byte, s config.Source, p config.Profile, limit, sourceLimit int, seed int64) (Parsed, error) {
	if s.Kind != "official" && s.Kind != "relay-json" && s.Kind != "text" && s.Kind != "csv" {
		return Parsed{}, errors.New("unknown source adapter")
	}
	if len(content) > 16<<20 {
		return Parsed{}, errors.New("source exceeds 16 MiB")
	}
	result := Parsed{Candidates: []model.Candidate{}, Diagnostics: []Diagnostic{}}
	validEntries := 0
	ports := selectedPorts(p)
	ipSeen := map[netip.Addr]bool{}
	familyCounts := map[bool]int{}
	type endpoint struct {
		ip   netip.Addr
		port int
	}
	seen := map[endpoint]struct{}{}
	rng := rand.New(rand.NewSource(seed))
	sourceIDs := []string{s.ID}
	add := func(ip netip.Addr, declared []int, scheme, remark, country string) {
		ip = ip.Unmap()
		if !ip.IsValid() || ip.Zone() != "" || !allowsFamily(ip, p.Family) {
			return
		}
		chosen := declared
		if len(chosen) == 0 || !p.RespectDeclaredPorts {
			chosen = nil
			for port := range ports {
				chosen = append(chosen, port)
			}
			sort.Ints(chosen)
		}
		for _, n := range chosen {
			if selected, ok := ports[n]; ok && (scheme == "" || scheme == selected) {
				candidate := model.Candidate{IP: ip, Port: n, Scheme: selected, SourceIDs: sourceIDs, Remark: remark, Country: country}
				if sourceLimit > 0 {
					key := endpoint{ip, n}
					if _, duplicate := seen[key]; duplicate {
						continue
					}
					seen[key] = struct{}{}
					result.Matched++
					// Reservoir sampling gives every distinct endpoint a chance
					// without storing the full expanded endpoint list.
					if len(result.Candidates) < sourceLimit {
						result.Candidates = append(result.Candidates, candidate)
					} else if slot := rng.Intn(result.Matched); slot < sourceLimit {
						result.Candidates[slot] = candidate
					}
					continue
				}
				if !ipSeen[ip] {
					if familyCounts[ip.Is4()] >= limit {
						return
					}
					ipSeen[ip] = true
					familyCounts[ip.Is4()]++
				}
				result.Candidates = append(result.Candidates, candidate)
			}
		}
	}
	if s.Kind == "relay-json" {
		var document struct {
			GeneratedAt string `json:"generated_at"`
			Data        []struct {
				IP    string `json:"ip"`
				Ports []int  `json:"port"`
				Meta  struct {
					Country string `json:"country"`
				} `json:"meta"`
			} `json:"data"`
		}
		if err := json.Unmarshal(content, &document); err != nil {
			return result, fmt.Errorf("%w: invalid relay JSON", ErrInvalidResponse)
		}
		if document.Data == nil {
			return result, fmt.Errorf("%w: relay JSON requires a data array", ErrInvalidResponse)
		}
		result.GeneratedAt = document.GeneratedAt
		if sourceLimit == 0 {
			rng.Shuffle(len(document.Data), func(i, j int) { document.Data[i], document.Data[j] = document.Data[j], document.Data[i] })
		}
		for i, row := range document.Data {
			ip, err := netip.ParseAddr(row.IP)
			valid := err == nil && ip.Zone() == "" && len(row.Ports) > 0 && len(row.Ports) <= 32
			for _, n := range row.Ports {
				if n < 1 || n > 65535 {
					valid = false
				}
			}
			if !valid {
				result.Diagnostics = append(result.Diagnostics, Diagnostic{i + 1, "invalid IP or declared ports"})
				continue
			}
			validEntries++
			add(ip, row.Ports, "", "", row.Meta.Country)
		}
	} else if s.Kind == "csv" {
		r := csv.NewReader(strings.NewReader(string(content)))
		r.FieldsPerRecord = -1
		head, err := r.Read()
		if err != nil {
			return result, fmt.Errorf("%w: CSV header required", ErrInvalidResponse)
		}
		columns := map[string]int{}
		for i, h := range head {
			columns[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
		}
		ipCol, ok := columns["ip"]
		if !ok {
			ipCol, ok = columns["host"]
		}
		if !ok {
			return result, fmt.Errorf("%w: CSV requires ip or host header", ErrInvalidResponse)
		}
		get := func(row []string, key string) string {
			i, ok := columns[key]
			if !ok || i >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[i])
		}
		for line := 2; ; line++ {
			row, err := r.Read()
			if err == io.EOF {
				break
			}
			if err != nil || ipCol >= len(row) {
				result.Diagnostics = append(result.Diagnostics, Diagnostic{line, "invalid CSV row"})
				continue
			}
			ip, e := netip.ParseAddr(strings.TrimSpace(row[ipCol]))
			port := get(row, "port")
			var declared []int
			if port != "" {
				n, err := strconv.Atoi(port)
				if err != nil || n < 1 || n > 65535 {
					e = errors.New("invalid port")
				}
				declared = []int{n}
			}
			scheme := get(row, "scheme")
			if scheme != "" && scheme != "http" && scheme != "https" {
				e = errors.New("invalid scheme")
			}
			if e != nil || ip.Zone() != "" {
				result.Diagnostics = append(result.Diagnostics, Diagnostic{line, "invalid IP, port or scheme"})
				continue
			}
			validEntries++
			add(ip, declared, scheme, get(row, "remark"), "")
		}
	} else {
		scanner := bufio.NewScanner(strings.NewReader(string(content)))
		scanner.Buffer(make([]byte, 4096), 64<<10)
		var prefixes []netip.Prefix
		for line := 1; scanner.Scan(); line++ {
			text := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
			if text == "" || strings.HasPrefix(text, "#") {
				continue
			}
			if prefix, err := netip.ParsePrefix(text); err == nil {
				prefixes = append(prefixes, prefix.Masked())
				validEntries++
				continue
			}
			if s.Kind == "official" {
				result.Diagnostics = append(result.Diagnostics, Diagnostic{line, "official source requires CIDR entries"})
				continue
			}
			ip, port, scheme, remark, err := parseLine(text)
			if err == nil && ip.Zone() != "" {
				err = errors.New("IPv6 zone identifiers are not supported")
			}
			if err != nil {
				result.Diagnostics = append(result.Diagnostics, Diagnostic{line, err.Error()})
				continue
			}
			validEntries++
			var declared []int
			if port != 0 {
				declared = []int{port}
			}
			add(ip, declared, scheme, remark, "")
		}
		if err := scanner.Err(); err != nil {
			return result, err
		}
		for _, ip := range SamplePrefixes(prefixes, p.Family, limit, seed) {
			add(ip, nil, "", "", "")
		}
	}
	if sourceLimit == 0 {
		result.Candidates = Deduplicate(result.Candidates)
		result.Matched = len(result.Candidates)
	}
	if len(result.Candidates) == 0 {
		if validEntries == 0 && (len(result.Diagnostics) > 0 || len(strings.TrimSpace(string(content))) == 0) {
			return result, ErrInvalidResponse
		}
		return result, ErrNoMatchingCandidates
	}
	return result, nil
}

func parseLine(line string) (netip.Addr, int, string, string, error) {
	remark := ""
	if i := strings.IndexByte(line, '#'); i >= 0 {
		remark = line[i+1:]
		line = strings.TrimSpace(line[:i])
	}
	scheme := ""
	port := 0
	if strings.Contains(line, "://") {
		u, err := url.Parse(line)
		if err != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return netip.Addr{}, 0, "", "", errors.New("invalid HTTP(S) endpoint")
		}
		scheme = u.Scheme
		host := u.Hostname()
		if u.Port() != "" {
			port, err = strconv.Atoi(u.Port())
		} else if scheme == "https" {
			port = 443
		} else {
			port = 80
		}
		ip, e := netip.ParseAddr(host)
		if e != nil || err != nil || port < 1 || port > 65535 {
			return netip.Addr{}, 0, "", "", errors.New("URL must contain a literal IP and valid port")
		}
		return ip, port, scheme, remark, nil
	}
	if ip, err := netip.ParseAddr(line); err == nil {
		return ip, 0, "", remark, nil
	}
	host, portText, err := net.SplitHostPort(line)
	if err != nil {
		return netip.Addr{}, 0, "", "", errors.New("expected IP, IPv4:port or [IPv6]:port")
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, 0, "", "", errors.New("invalid IP")
	}
	port, err = strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return netip.Addr{}, 0, "", "", errors.New("invalid port")
	}
	return ip, port, "", remark, nil
}

func Deduplicate(candidates []model.Candidate) []model.Candidate {
	index := map[string]int{}
	out := []model.Candidate{}
	for _, c := range candidates {
		c.IP = c.IP.Unmap()
		key := c.Key()
		if i, ok := index[key]; ok {
			for _, id := range c.SourceIDs {
				found := false
				for _, existing := range out[i].SourceIDs {
					if id == existing {
						found = true
						break
					}
				}
				if !found {
					out[i].SourceIDs = append(out[i].SourceIDs, id)
				}
			}
			continue
		}
		index[key] = len(out)
		out = append(out, c)
	}
	return out
}

// SampleCandidates randomly limits an already expanded candidate slice. It is
// kept as a public utility for callers that need deterministic post-processing.
func SampleCandidates(input []model.Candidate, limit int, seed int64) []model.Candidate {
	if limit <= 0 || len(input) <= limit {
		return input
	}
	indices := make([]int, len(input))
	for i := range indices {
		indices[i] = i
	}
	rand.New(rand.NewSource(seed)).Shuffle(len(indices), func(i, j int) { indices[i], indices[j] = indices[j], indices[i] })
	out := make([]model.Candidate, 0, limit)
	for _, index := range indices[:limit] {
		out = append(out, input[index])
	}
	return out
}

// Prefix quotas bound work before expansion, including IPv6 /0 input.
func SamplePrefixes(input []netip.Prefix, family string, limit int, seed int64) []netip.Addr {
	if family == "dual" {
		return append(SamplePrefixes(input, "ipv4", limit, seed), SamplePrefixes(input, "ipv6", limit, seed)...)
	}
	if limit <= 0 {
		return nil
	}
	unique := map[netip.Prefix]bool{}
	var prefixes []netip.Prefix
	for _, p := range input {
		if p.IsValid() && allowsFamily(p.Addr(), family) {
			p = p.Masked()
			if !unique[p] {
				unique[p] = true
				prefixes = append(prefixes, p)
			}
		}
	}
	sort.Slice(prefixes, func(i, j int) bool {
		if c := prefixes[i].Addr().Compare(prefixes[j].Addr()); c != 0 {
			return c < 0
		}
		return prefixes[i].Bits() < prefixes[j].Bits()
	})
	var disjoint []netip.Prefix
	for _, p := range prefixes {
		covered := false
		if len(disjoint) > 0 {
			existing := disjoint[len(disjoint)-1]
			if existing.Contains(p.Addr()) && existing.Bits() <= p.Bits() {
				covered = true
			}
		}
		if !covered {
			disjoint = append(disjoint, p)
		}
	}
	rng := rand.New(rand.NewSource(seed))
	out := []netip.Addr{}
	seen := map[netip.Addr]bool{}
	if len(disjoint) == 0 {
		return out
	}
	capacities := make([]int, len(disjoint))
	quotas := make([]int, len(disjoint))
	for i, p := range disjoint {
		stratum := 48
		if p.Addr().Is4() {
			stratum = 24
		}
		if stratum < p.Bits() {
			stratum = p.Bits()
		}
		capacity := new(big.Int).Lsh(big.NewInt(1), uint(stratum-p.Bits()))
		capacities[i] = limit
		if capacity.IsInt64() && capacity.Int64() < int64(limit) {
			capacities[i] = int(capacity.Int64())
		}
	}
	for remaining := limit; remaining > 0; {
		changed := false
		for i, capacity := range capacities {
			if quotas[i] >= capacity {
				continue
			}
			quotas[i]++
			remaining--
			changed = true
			if remaining == 0 {
				break
			}
		}
		if !changed {
			break
		}
	}
	for i, p := range disjoint {
		quota := quotas[i]
		if quota == 0 {
			continue
		}
		bits := 128
		stratum := 48
		raw := p.Addr().AsSlice()
		if p.Addr().Is4() {
			bits = 32
			stratum = 24
		}
		if stratum < p.Bits() {
			stratum = p.Bits()
		}
		strata := new(big.Int).Lsh(big.NewInt(1), uint(stratum-p.Bits()))
		count := quota
		if strata.IsInt64() && strata.Int64() < int64(count) {
			count = int(strata.Int64())
		}
		base := new(big.Int).SetBytes(raw)
		used := map[string]bool{}
		for n := 0; n < count; n++ {
			var bucket *big.Int
			for {
				bucket = new(big.Int).Rand(rng, strata)
				if !used[bucket.String()] {
					used[bucket.String()] = true
					break
				}
			}
			value := new(big.Int).Add(base, new(big.Int).Lsh(bucket, uint(bits-stratum)))
			hostCount := new(big.Int).Lsh(big.NewInt(1), uint(bits-stratum))
			value.Add(value, new(big.Int).Rand(rng, hostCount))
			bytes := value.FillBytes(make([]byte, bits/8))
			ip, ok := netip.AddrFromSlice(bytes)
			if ok && !seen[ip] {
				seen[ip] = true
				out = append(out, ip)
			}
		}
	}
	return out
}

// LimitFamilies samples unique addresses globally, preserving their selected ports.
func LimitFamilies(input []model.Candidate, limit int, seed int64) []model.Candidate {
	input = Deduplicate(input)
	ips := map[netip.Addr]bool{}
	var v4, v6 []netip.Addr
	for _, c := range input {
		if ips[c.IP] {
			continue
		}
		ips[c.IP] = true
		if c.IP.Is4() {
			v4 = append(v4, c.IP)
		} else {
			v6 = append(v6, c.IP)
		}
	}
	rng := rand.New(rand.NewSource(seed))
	keep := map[netip.Addr]bool{}
	for _, family := range [][]netip.Addr{v4, v6} {
		rng.Shuffle(len(family), func(i, j int) { family[i], family[j] = family[j], family[i] })
		for i, ip := range family {
			if i >= limit {
				break
			}
			keep[ip] = true
		}
	}
	out := []model.Candidate{}
	for _, c := range input {
		if keep[c.IP] {
			out = append(out, c)
		}
	}
	return out
}
