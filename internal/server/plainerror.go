package server

import (
	"errors"
	"regexp"
	"strings"
)

// What a PC answers when something fails is often PowerShell's own error report, with line numbers and rows of tildes.
// plainError turns it into a sentence a person can act on. The original stays available as a technical detail.

var (
	rePSPlace  = regexp.MustCompile(`(?i)\.ps1:\d+`)
	rePSDetail = regexp.MustCompile(`^\s*\+`)
	rePSCmdlet = regexp.MustCompile(`^[A-Z][A-Za-z]+-[A-Za-z0-9]+ ?: `)
	reSpaces   = regexp.MustCompile(`\s+`)
)

var knownErrors = []struct {
	has  []string // any of these, in lower case
	text string
}{
	{[]string{"unknown command"}, "The Helm agent on this PC is too old for this. Update the agent and try again."},
	{[]string{"agent disconnected"}, "The PC lost its connection to Helm before it was finished."},
	{[]string{"timed out"}, "The PC took too long to answer. It may be busy or asleep."},
	{[]string{"already running on this"}, "The PC is busy with another installation. Try again in a few minutes."},
	{[]string{"0x80070422"}, "The Windows Update service is turned off on this PC."},
	{[]string{"0x80072ee2", "0x80072efd", "0x80072ee7", "0x8024402c"}, "The PC could not reach Microsoft's update servers. Check its internet connection."},
	{[]string{"0x80070005", "access is denied", "unauthorizedaccess"}, "The PC did not allow it (access denied)."},
	{[]string{"no space left", "not enough space on the disk"}, "The disk of the PC is full."},
}

const parserText = "This could not start on the PC. Try again, and update the agent if it keeps happening."

// jobError is what a failed command returns: a readable message, and the PC's own report where there is one.
type jobError struct{ msg, raw string }

func (e jobError) Error() string { return e.msg }

func errorRaw(err error) string {
	var j jobError
	if errors.As(err, &j) && j.raw != "" {
		return j.raw
	}
	return err.Error()
}

func plainError(msg string) string {
	low := strings.ToLower(msg)
	for _, k := range knownErrors {
		for _, h := range k.has {
			if strings.Contains(low, h) {
				return k.text
			}
		}
	}
	return tidyPS(msg)
}

// tidyPS takes the message out of a PowerShell error report and leaves any other text as it is.
func tidyPS(msg string) string {
	low := strings.ToLower(msg)
	if !strings.Contains(low, ".ps1:") && !strings.Contains(low, "categoryinfo") {
		return strings.TrimSpace(msg)
	}
	if strings.Contains(low, "parsererror") || strings.Contains(low, "parentcontainserrorrecordexception") {
		return parserText
	}
	var keep []string
	for _, l := range strings.Split(msg, "\n") {
		if rePSPlace.MatchString(l) || rePSDetail.MatchString(l) {
			continue
		}
		if l = strings.TrimSpace(l); l != "" {
			keep = append(keep, l)
		}
	}
	out := rePSCmdlet.ReplaceAllString(reSpaces.ReplaceAllString(strings.Join(keep, " "), " "), "")
	if out == "" {
		return "The PC reported an error without an explanation."
	}
	return clip(out, 300)
}

var scanLabels = map[string]string{"scan.software": "Installed programs", "scan.config": "Settings", "scan.ports": "Open ports", "updates.check": "Missing updates"}

// scanError is one line of "some checks did not complete".
func scanError(check, msg string) string {
	label := scanLabels[check]
	if label == "" {
		label = check
	}
	return label + ": " + plainError(msg)
}
