package agent

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

// AppHit is one result of searching a package manager (winget on Windows, Homebrew on a Mac).
type AppHit struct {
	Name    string `json:"name"`
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
	Source  string `json:"source,omitempty"`
}

var reAppQuery = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._+-]{0,59}$`)

func appQuery(c *cmdCtx) (string, error) {
	var args struct {
		Q string `json:"q"`
	}
	if err := decode(c.args, &args); err != nil {
		return "", err
	}
	q := strings.TrimSpace(args.Q)
	if !reAppQuery.MatchString(q) {
		return "", errors.New("type 2 to 60 letters or digits to search")
	}
	return q, nil
}

// parseWingetSearch reads the table `winget search` prints: it finds the dashed line, takes the header above it and
// slices each row at the header's column starts. Columns are found by name, so a missing Match column is fine.
func parseWingetSearch(out string) []AppHit {
	lines := cleanWingetOutput(out)
	sep := -1
	for i, ln := range lines {
		if i > 0 && reDashes.MatchString(strings.TrimSpace(ln)) {
			sep = i
			break
		}
	}
	if sep < 1 {
		return nil
	}
	header := []rune(lines[sep-1]) // columns are counted in characters: "…" and accents take several bytes
	type col struct {
		name  string
		start int
	}
	var cols []col
	inWord := false
	for i, r := range header {
		if r != ' ' && !inWord {
			cols = append(cols, col{start: i})
			inWord = true
		} else if r == ' ' {
			inWord = false
		}
	}
	for i := range cols {
		end := len(header)
		if i+1 < len(cols) {
			end = cols[i+1].start
		}
		cols[i].name = strings.ToLower(strings.TrimSpace(string(header[cols[i].start:end])))
	}
	idx := func(n string) int {
		for i, c := range cols {
			if c.name == n {
				return i
			}
		}
		return -1
	}
	iName, iID, iVer, iSrc := idx("name"), idx("id"), idx("version"), idx("source")
	if iName < 0 || iID < 0 {
		return nil
	}
	cut := func(row []rune, k int) string {
		if k < 0 || cols[k].start >= len(row) {
			return ""
		}
		end := len(row)
		if k+1 < len(cols) && cols[k+1].start < end {
			end = cols[k+1].start
		}
		return strings.TrimSpace(string(row[cols[k].start:end]))
	}
	var hits []AppHit
	for _, ln := range lines[sep+1:] {
		row := []rune(ln)
		if strings.TrimSpace(ln) == "" || len(row) <= cols[iID].start {
			break
		}
		h := AppHit{Name: cut(row, iName), ID: cut(row, iID), Version: cut(row, iVer), Source: cut(row, iSrc)}
		if h.ID != "" && reWingetID.MatchString(h.ID) {
			hits = append(hits, h)
		}
		if len(hits) >= 30 {
			break
		}
	}
	return hits
}

func (a *Agent) cmdAppSearch(ctx context.Context, c *cmdCtx) (any, error) {
	q, err := appQuery(c)
	if err != nil {
		return nil, err
	}
	exe, err := a.wingetPath()
	if err != nil {
		return nil, err
	}
	out, _, err := a.runWinget(ctx, exe, []string{"search", q, "--source", "winget", "--accept-source-agreements", "--disable-interactivity"}, 90*time.Second, nil)
	if err != nil {
		return nil, err
	}
	hits := parseWingetSearch(out)
	if hits == nil {
		hits = []AppHit{}
	}
	return map[string]any{"hits": hits}, nil
}
