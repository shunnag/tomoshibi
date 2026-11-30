// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Command checklinks checks the relative links of Markdown files: every
// link or image to a file of the repository must name an existing file or
// directory, and a #fragment that points into a Markdown file must name
// one of its headings (GitHub's anchors) or an explicit <a id> or <a name>.
// External links (a URL scheme or //) are not fetched. Links inside fenced
// code blocks and code spans are ignored.
//
//	go run ./scripts/checklinks README.md docs     # "make docs-links"
//
// Arguments are Markdown files or directories (searched for *.md). The exit
// status is 1 when a link is broken and 2 on a usage or read error.
package main

import (
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: checklinks FILE.md|DIR...")
		os.Exit(2)
	}
	files, err := collect(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "checklinks:", err)
		os.Exit(2)
	}
	c := &checker{anchors: map[string]map[string]bool{}}
	var broken []string
	links := 0
	for _, f := range files {
		b, err := c.check(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, "checklinks:", err)
			os.Exit(2)
		}
		broken = append(broken, b...)
		links += c.count
	}
	for _, b := range broken {
		fmt.Println(b)
	}
	if len(broken) > 0 {
		fmt.Printf("checklinks: %d broken link(s) in %d file(s)\n", len(broken), len(files))
		os.Exit(1)
	}
	fmt.Printf("checklinks: %d local links in %d Markdown files: ok\n", links, len(files))
}

// collect expands directories into their Markdown files, sorted.
func collect(args []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, a := range args {
		fi, err := os.Stat(a)
		if err != nil {
			return nil, err
		}
		if !fi.IsDir() {
			if !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
			continue
		}
		err = filepath.WalkDir(a, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) && p != a {
				return filepath.SkipDir
			}
			if !d.IsDir() && strings.HasSuffix(d.Name(), ".md") && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(out)
	return out, nil
}

type checker struct {
	anchors map[string]map[string]bool // Markdown file -> its anchors
	count   int                        // local links of the last file checked
}

var (
	// inline links and images: [text](target "title") and ![alt](target)
	inlineRE = regexp.MustCompile(`!?\[(?:[^\]\\]|\\.)*\]\(\s*<?([^)\s>]*)>?(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)`)
	// reference definitions: [label]: target
	refRE = regexp.MustCompile(`^\s{0,3}\[[^\]]+\]:\s*<?(\S+?)>?(?:\s+.*)?$`)
	// HTML attributes that hold links
	attrRE = regexp.MustCompile(`(?i)\b(?:href|src)\s*=\s*"([^"]*)"`)
	// explicit anchors
	idRE = regexp.MustCompile(`(?i)<a\s+[^>]*\b(?:id|name)\s*=\s*"([^"]+)"`)
	// ATX headings
	headingRE = regexp.MustCompile(`^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$`)
	// code spans
	codeRE   = regexp.MustCompile("`+[^`]*`+")
	schemeRE = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
)

// lines returns the lines of a Markdown file outside fenced code blocks
// (nil for lines inside them, so that line numbers stay right).
func lines(text string) []*string {
	var out []*string
	fence := ""
	for _, l := range strings.Split(text, "\n") {
		t := strings.TrimLeft(l, " ")
		if fence == "" && (strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~")) {
			fence = t[:3]
			out = append(out, nil)
			continue
		}
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			out = append(out, nil)
			continue
		}
		s := l
		out = append(out, &s)
	}
	return out
}

func (c *checker) check(file string) ([]string, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	c.count = 0
	var broken []string
	for i, lp := range lines(string(b)) {
		if lp == nil {
			continue
		}
		l := codeRE.ReplaceAllString(*lp, "")
		var targets []string
		for _, m := range inlineRE.FindAllStringSubmatch(l, -1) {
			targets = append(targets, m[1])
		}
		if m := refRE.FindStringSubmatch(l); m != nil {
			targets = append(targets, m[1])
		}
		for _, m := range attrRE.FindAllStringSubmatch(l, -1) {
			targets = append(targets, m[1])
		}
		for _, t := range targets {
			if t == "" || schemeRE.MatchString(t) || strings.HasPrefix(t, "//") {
				continue
			}
			c.count++
			if msg := c.resolve(file, t); msg != "" {
				broken = append(broken, fmt.Sprintf("%s:%d: %s: %s", file, i+1, t, msg))
			}
		}
	}
	return broken, nil
}

// resolve checks one local link of file; it returns "" when it is fine.
func (c *checker) resolve(file, target string) string {
	path, frag, _ := strings.Cut(target, "#")
	if p, err := url.PathUnescape(path); err == nil {
		path = p
	}
	dest := file
	if path != "" {
		if strings.HasPrefix(path, "/") {
			return "absolute path (use a path relative to the file)"
		}
		dest = filepath.Join(filepath.Dir(file), filepath.FromSlash(path))
		if _, err := os.Stat(dest); err != nil {
			return "no such file"
		}
	}
	if frag == "" || !strings.HasSuffix(dest, ".md") {
		return ""
	}
	if f, err := url.PathUnescape(frag); err == nil {
		frag = f
	}
	anchors, err := c.anchorsOf(dest)
	if err != nil {
		return err.Error()
	}
	if !anchors[frag] {
		return "no heading with this anchor in " + filepath.ToSlash(dest)
	}
	return ""
}

func (c *checker) anchorsOf(file string) (map[string]bool, error) {
	if a, ok := c.anchors[file]; ok {
		return a, nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	a := map[string]bool{}
	used := map[string]int{}
	for _, lp := range lines(string(b)) {
		if lp == nil {
			continue
		}
		for _, m := range idRE.FindAllStringSubmatch(*lp, -1) {
			a[m[1]] = true
		}
		m := headingRE.FindStringSubmatch(*lp)
		if m == nil {
			continue
		}
		s := Slug(m[2])
		if n := used[s]; n > 0 {
			a[fmt.Sprintf("%s-%d", s, n)] = true
		} else {
			a[s] = true
		}
		used[s]++
	}
	c.anchors[file] = a
	return a, nil
}

var (
	linkTextRE = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	tagRE      = regexp.MustCompile(`<[^>]+>`)
)

// Slug is GitHub's anchor of a heading: the text as rendered, lower-cased,
// without the characters that are not letters, marks, numbers, connector
// punctuation, spaces or hyphens, and with each space turned into a hyphen.
func Slug(heading string) string {
	t := linkTextRE.ReplaceAllString(heading, "$1")
	t = tagRE.ReplaceAllString(t, "")
	t = strings.NewReplacer("`", "", "*", "").Replace(t)
	t = strings.ToLower(strings.TrimSpace(t))
	var sb strings.Builder
	for _, r := range t {
		switch {
		case r == ' ':
			sb.WriteByte('-')
		case r == '-' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || unicode.Is(unicode.Pc, r):
			sb.WriteRune(r)
		}
	}
	return sb.String()
}
