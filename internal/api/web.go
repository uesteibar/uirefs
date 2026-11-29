package api

import (
	"io/fs"
	"net/http"
	"regexp"
)

const controllerFile = "demo-controller.js"

// serveWebFile answers with one file of the embedded web folder and an exact
// content type; 404 when the folder does not have it.
func (s *Server) serveWebFile(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := fs.ReadFile(s.web, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Write(data)
	}
}

// withController injects web/demo-controller.js into a demo page. Without the
// file the demo is served as stored.
func (s *Server) withController(page []byte) []byte {
	script, err := fs.ReadFile(s.web, controllerFile)
	if err != nil || len(script) == 0 {
		return page
	}
	return injectController(page, script)
}

var (
	headOpen    = regexp.MustCompile(`(?i)<head(?:\s[^>]*)?>`)
	htmlOpen    = regexp.MustCompile(`(?i)<html(?:\s[^>]*)?>`)
	doctypeOpen = regexp.MustCompile(`(?i)<!doctype[^>]*>`)
)

// injectController puts the script inline before every script of the demo:
// right after <head>, else after <html>, else after the doctype, else at the
// start. Inserting before a doctype would switch the page to quirks mode.
func injectController(page, script []byte) []byte {
	tag := append(append([]byte("<script>"), script...), "</script>"...)
	at := 0
	for _, re := range []*regexp.Regexp{headOpen, htmlOpen, doctypeOpen} {
		if loc := re.FindIndex(page); loc != nil {
			at = loc[1]
			break
		}
	}
	out := make([]byte, 0, len(page)+len(tag))
	out = append(out, page[:at]...)
	out = append(out, tag...)
	return append(out, page[at:]...)
}
