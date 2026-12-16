package maps

import (
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"time"
)

var blocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is6() && ip.As16()[0]>>5 != 1 {
		return false
	}
	for _, r := range blocked {
		if r.Contains(ip) {
			return false
		}
	}
	return true
}
func dialMap(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: 3 * time.Second}
	for _, ip := range ips {
		if !publicIP(ip) {
			continue
		}
		conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("no public map address")
}

var mapTransport = &http.Transport{DialContext: dialMap, DisableKeepAlives: true, MaxResponseHeaderBytes: 65536}

func (l *Link) Resolve(ctx context.Context) (Point, bool) { return l.resolve(ctx, mapTransport) }
func (l *Link) resolve(ctx context.Context, tr http.RoundTripper) (Point, bool) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for i := 0; i <= 10 && l != nil && ctx.Err() == nil; i++ {
		u := l.u
		if u.User != nil || u.Port() != "" && !(u.Scheme == "https" && u.Port() == "443" || u.Scheme == "http" && u.Port() == "80") {
			break
		}
		if p := l.direct(); p.valid() {
			return l.normalize(p)
		}
		if u.Scheme != "https" && u.Scheme != "http" {
			break
		}
		req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
		if err != nil {
			break
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
		resp, err := tr.RoundTrip(req)
		if err != nil {
			break
		}
		switch resp.StatusCode {
		case 301, 302, 303, 307, 308:
			resp.Body.Close()
			loc := resp.Header.Get("Location")
			if loc == "" {
				return Point{}, false
			}
			next, err := u.Parse(loc)
			if err != nil {
				return Point{}, false
			}
			l = classify(next)
		case 200:
			defer resp.Body.Close()
			typ, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
			if err != nil || typ != "text/html" {
				return Point{}, false
			}
			body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
			if err != nil {
				return Point{}, false
			}
			return l.normalize(htmlPoint(string(body), l.provider))
		default:
			resp.Body.Close()
			return Point{}, false
		}
	}
	return Point{}, false
}
func (l *Link) normalize(p Point) (Point, bool) {
	if l.provider == "amap" && l.u.Query().Get("coordinate") != "wgs84" {
		p = p.wgs84()
	}
	return p, p.valid()
}
