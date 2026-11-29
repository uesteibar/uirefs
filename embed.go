// Package uirefs embeds the web UI that the binary serves at /.
package uirefs

import (
	"embed"
	"io/fs"
	"path"
	"sort"
)

// WebFS holds the files of web/ (HTML, CSS, JS and fonts, no build step).
//
//go:embed web
var WebFS embed.FS

// skillFiles holds the SKILL.md of every skill in skills/. `uirefs init` reads
// the skill names from it, so the list is never written down twice.
//
//go:embed skills/*/SKILL.md
var skillFiles embed.FS

// SkillNames lists the skills of this repository, sorted.
func SkillNames() []string {
	files, err := fs.Glob(skillFiles, "skills/*/SKILL.md")
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		names = append(names, path.Base(path.Dir(f)))
	}
	sort.Strings(names)
	return names
}
