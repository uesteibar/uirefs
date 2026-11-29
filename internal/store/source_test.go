package store

import "testing"

func TestNormalizeSourceURL(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://x.com/ada/status/1", "https://x.com/ada/status/1"},
		{"HTTPS://X.com/ada/status/1", "https://x.com/ada/status/1"},
		{"https://twitter.com/ada/status/1?s=20&t=abc", "https://x.com/ada/status/1"},
		{"https://mobile.twitter.com/ada/status/1", "https://x.com/ada/status/1"},
		{"https://www.twitter.com/ada/status/1/", "https://x.com/ada/status/1"},
		{"https://fxtwitter.com/ada/status/1", "https://x.com/ada/status/1"},
		{"https://vxtwitter.com/ada/status/1", "https://x.com/ada/status/1"},
		{"https://fixupx.com/ada/status/1?foo=bar", "https://x.com/ada/status/1"},
		{"https://x.com/ada/status/1#frag", "https://x.com/ada/status/1"},
		{"https://www.Example.com/ui/?utm_source=a&utm_medium=b&page=2", "https://example.com/ui?page=2"},
		{"https://example.com/ui?ref=home&ref_src=x&s=1&t=2&fbclid=3&gclid=4", "https://example.com/ui"},
		{"https://example.com/ui?b=2&a=1", "https://example.com/ui?b=2&a=1"},
		{"https://example.com/ui?q=a%20b&utm_x=1", "https://example.com/ui?q=a%20b"},
		{"https://example.com", "https://example.com/"},
		{"https://example.com/", "https://example.com/"},
		{"https://example.com/#top", "https://example.com/"},
		{"http://example.com/a/b/", "http://example.com/a/b"},
		{"https://example.com:8080/a", "https://example.com:8080/a"},
		{"https://notwitter.com/a", "https://notwitter.com/a"},
	}
	for _, c := range cases {
		got, err := normalizeSourceURL(c.in)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("%q\n got %q\nwant %q", c.in, got, c.want)
		}
	}

	for _, bad := range []string{"", "not a url", "ftp://example.com/a", "https://"} {
		if _, err := normalizeSourceURL(bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}
