package golang

import (
	"bufio"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

// ParseProfile reads a Go coverage profile and returns, per file (relative
// to the workspace root), each line that a block covers: true when any block
// covering it ran. Files of packages outside ws are left out.
func ParseProfile(r io.Reader, ws *Workspace) (map[string]map[int]bool, error) {
	out := map[string]map[int]bool{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if first {
			first = false
			if strings.HasPrefix(line, "mode:") {
				continue
			}
		}
		if line == "" {
			continue
		}
		file, startLine, endLine, count, err := parseBlock(line)
		if err != nil {
			return nil, err
		}
		pkg := ws.Package(path.Dir(file))
		if pkg == nil {
			continue
		}
		rel := path.Base(file)
		if pkg.Dir != "." {
			rel = pkg.Dir + "/" + rel
		}
		lines := out[rel]
		if lines == nil {
			lines = map[int]bool{}
			out[rel] = lines
		}
		for l := startLine; l <= endLine; l++ {
			lines[l] = lines[l] || count > 0
		}
	}
	return out, sc.Err()
}

// parseBlock parses "file.go:3.30,5.16 2 1".
func parseBlock(line string) (file string, startLine, endLine, count int, err error) {
	bad := fmt.Errorf("malformed coverage line %q", line)
	colon := strings.LastIndexByte(line, ':')
	if colon < 0 {
		return "", 0, 0, 0, bad
	}
	file = line[:colon]
	fields := strings.Fields(line[colon+1:])
	if len(fields) != 3 {
		return "", 0, 0, 0, bad
	}
	span := strings.Split(fields[0], ",")
	if len(span) != 2 {
		return "", 0, 0, 0, bad
	}
	lineOf := func(pos string) (int, error) {
		l, _, ok := strings.Cut(pos, ".")
		if !ok {
			return 0, bad
		}
		return strconv.Atoi(l)
	}
	if startLine, err = lineOf(span[0]); err != nil {
		return "", 0, 0, 0, bad
	}
	if endLine, err = lineOf(span[1]); err != nil {
		return "", 0, 0, 0, bad
	}
	if count, err = strconv.Atoi(fields[2]); err != nil {
		return "", 0, 0, 0, bad
	}
	return file, startLine, endLine, count, nil
}
