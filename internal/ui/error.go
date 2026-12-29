package ui

import (
	"errors"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/neoighodaro/lid/internal/failure"
)

// RenderError lays out an error for the terminal: problem, then where lid found
// it, then what to do. One long colon-chained sentence is the hardest form to
// read at the end of a command, so the parts get their own lines and colours.
func RenderError(err error) string {
	return renderError(Err, err)
}

func renderError(s Styles, err error) string {
	var f *failure.Error
	if !errors.As(err, &f) {
		return s.Error.Render("Error:") + " " + s.Strong.Render(err.Error())
	}

	var details []string
	for _, part := range []struct {
		label string
		value string
		style lipgloss.Style
	}{
		{"in ", f.In, s.Accent},
		{"fix", f.Fix, s.Success},
	} {
		if part.value == "" {
			continue
		}
		details = append(details, "  "+s.Faint.Render(part.label)+"  "+part.style.Render(part.value))
	}

	out := s.Error.Render("Error:") + " " + s.Strong.Render(f.What)
	if len(details) > 0 {
		out += "\n\n" + strings.Join(details, "\n")
	}
	return out
}

// Warning is one thing the user must not miss: what is wrong, why it matters,
// and what to do about it.
type Warning struct {
	Title string
	Body  string
	Fix   string
}

// RenderWarnings puts every warning a command has into a single box, so that
// several of them read as one notice rather than a wall of them, and cannot be
// mistaken for the single-line notes a start prints.
func RenderWarnings(warnings ...Warning) string {
	return renderWarnings(Err, warnings)
}

func RenderWarning(title, body, fix string) string {
	return renderWarnings(Err, []Warning{{Title: title, Body: body, Fix: fix}})
}

func renderWarnings(s Styles, warnings []Warning) string {
	inner := warningWidth - 4
	parts := make([]string, 0, len(warnings))
	for _, w := range warnings {
		part := s.Warn.Bold(true).Render("Warning: "+w.Title) + "\n\n" + s.Strong.Bold(false).Render(w.Body)
		if w.Fix != "" {
			part += "\n\n" + s.Faint.Render("fix") + "  " + s.Success.Render(w.Fix)
		}
		parts = append(parts, part)
	}
	rule := "\n\n" + s.Faint.Render(strings.Repeat("─", inner)) + "\n\n"
	return s.Warn.
		Border(lipgloss.RoundedBorder()).
		BorderForeground(Yellow).
		Padding(0, 1).
		Width(warningWidth).
		Render(strings.Join(parts, rule))
}

const warningWidth = 76
