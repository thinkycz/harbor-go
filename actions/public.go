package actions

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"app/models"
	"app/services"
)

var hostname = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, network := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001::/23", "2001:db8::/32", "2002::/16"} {
		if netip.MustParsePrefix(network).Contains(ip) {
			return false
		}
	}
	return ip.Is4() || netip.MustParsePrefix("2000::/3").Contains(ip)
}

// Resolve once and connect directly to a public address. Never follow redirects or use a proxy.
func publicDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if services.Laboratory() {
		target, e := services.LabAddress(host, port)
		if e != nil {
			return nil, e
		}
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, target)
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if !publicAddress(ip) {
			continue
		}
		conn, e := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if e == nil {
			return conn, nil
		}
	}
	return nil, errors.New("no reachable public address")
}

func probeDomain(ctx context.Context, client *http.Client, domain, scheme string) models.Resource {
	row := models.Resource{"name": domain, "scheme": scheme, "state": "Inaccessible"}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, "GET", scheme+"://"+domain+"/", nil)
	if err != nil {
		return row
	}
	res, err := client.Do(req)
	row["ms"] = strconv.FormatInt(time.Since(start).Milliseconds(), 10)
	if err != nil {
		row["review"] = "Check public DNS, connectivity and TLS trust"
		return row
	}
	res.Body.Close()
	row["status"] = strconv.Itoa(res.StatusCode)
	if res.TLS != nil && len(res.TLS.PeerCertificates) > 0 {
		expiry := res.TLS.PeerCertificates[0].NotAfter
		row["expires"] = expiry.UTC().Format("2006-01-02")
		if time.Until(expiry) <= 30*24*time.Hour {
			row["review"] = "Verify certificate renewal"
		}
	}
	if res.StatusCode >= 200 && res.StatusCode < 400 {
		row["lastSuccess"] = time.Now().UTC().Format(time.RFC3339)
		row["state"] = "Healthy"
	} else {
		row["review"] = "Verify the route and application logs"
	}
	if row["review"] != "" {
		row["state"] = "Degraded"
	}
	return row
}

func publicChecks(ctx context.Context, sites report) report {
	if sites.Issue != "" {
		return report{Issue: "Refresh nginx inventory first"}
	}
	targets := map[string]string{}
	for _, site := range sites.Items {
		if site["state"] != "Enabled" {
			continue
		}
		for _, name := range strings.Fields(strings.ToLower(site["domains"])) {
			if len(name) > 253 || !hostname.MatchString(name) || strings.HasSuffix(name, ".localhost") {
				continue
			}
			if services.Laboratory() {
				port := "80"
				if site["tls"] == "Yes" {
					port = "443"
				}
				if _, err := services.LabAddress(name, port); err != nil {
					continue
				}
			} else if strings.HasSuffix(name, ".test") {
				continue
			}
			if site["tls"] == "Yes" {
				targets[name] = "https"
			} else if targets[name] == "" {
				targets[name] = "http"
			}
		}
	}
	if len(targets) > 100 {
		return report{Issue: "Over 100 hostnames. Review nginx mappings."}
	}
	ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 7 * time.Second, Transport: &http.Transport{DialContext: publicDial, DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	names := make([]string, 0, len(targets))
	for name := range targets {
		names = append(names, name)
	}
	slices.Sort(names)
	items := make([]models.Resource, len(names))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	for i, name := range names {
		slots <- struct{}{}
		wg.Go(func() { defer func() { <-slots }(); items[i] = probeDomain(ctx, client, name, targets[name]) })
	}
	wg.Wait()
	return report{Items: items}
}

func VerifyRoute(ctx context.Context, p models.Project, monitoring []models.Resource) models.Resource {
	tls := "Yes"
	if services.Laboratory() && p.Settings.V["scheme"] == "http" {
		tls = "No"
	}
	r := publicChecks(ctx, report{Items: []models.Resource{{"domains": p.Domain, "state": "Enabled", "tls": tls}}})
	if len(r.Items) == 1 {
		applyExpectations(r.Items, monitoring)
		return r.Items[0]
	}
	return models.Resource{"state": "Unknown"}
}
