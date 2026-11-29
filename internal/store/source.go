package store

import (
	"net/url"
	"strings"
)

// tweetHosts are the hosts that serve the same X post; they all normalize to
// tweetHost.
const tweetHost = "x.com"

var tweetHosts = map[string]bool{
	"x.com": true, "twitter.com": true, "mobile.twitter.com": true,
	"fxtwitter.com": true, "vxtwitter.com": true, "fixupx.com": true,
}

// trackingParams are dropped from the query of a normalized URL, next to every
// utm_* parameter.
var trackingParams = map[string]bool{
	"ref": true, "ref_src": true, "s": true, "t": true, "fbclid": true, "gclid": true,
}

// normalizeSourceURL returns the form in which two source URLs are compared
// for duplicates: lower-case scheme and host without "www.", X mirrors as
// x.com, no fragment, no tracking parameters (the whole query for x.com) and
// no trailing slash except on the root path. The remaining query keeps its
// order and encoding.
func normalizeSourceURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", invalid("source_url must be an http(s) URL")
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if tweetHosts[host] {
		host = tweetHost
	}
	if port := u.Port(); port != "" {
		host += ":" + port
	}

	path := u.EscapedPath()
	if path == "" {
		path = "/"
	} else if path != "/" {
		path = strings.TrimSuffix(path, "/")
	}

	var query []string
	if host != tweetHost {
		for _, pair := range strings.Split(u.RawQuery, "&") {
			key, _, _ := strings.Cut(pair, "=")
			if k, err := url.QueryUnescape(key); err == nil {
				key = k
			}
			key = strings.ToLower(key)
			if pair == "" || trackingParams[key] || strings.HasPrefix(key, "utm_") {
				continue
			}
			query = append(query, pair)
		}
	}

	out := strings.ToLower(u.Scheme) + "://" + host + path
	if len(query) > 0 {
		out += "?" + strings.Join(query, "&")
	}
	return out, nil
}
