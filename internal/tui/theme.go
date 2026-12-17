package tui

import "github.com/charmbracelet/lipgloss"

type semanticTheme struct {
	text, muted, pass, warning, fail, unknown, stale string
	title, active, selected, border, background      string
	styles                                           map[string]lipgloss.Style
}

func paletteFor(name string) semanticTheme {
	if name == "light" {
		// #e64553 stays visibly red when Lip Gloss downsamples to ANSI256.
		return semanticTheme{text: "#4c4f69", muted: "#6c6f85", pass: "#40a02b", warning: "#df8e1d", fail: "#e64553", unknown: "#6c6f85", stale: "#fe640b", title: "#1e66f5", active: "#179299", selected: "#ccd0da", border: "#9ca0b0", background: "#eff1f5"}
	}
	return semanticTheme{text: "#CDD6F4", muted: "#9399B2", pass: "#A6E3A1", warning: "#F9E2AF", fail: "#F38BA8", unknown: "#9399B2", stale: "#FAB387", title: "#89B4FA", active: "#94E2D5", selected: "#313244", border: "#45475A", background: "#1E1E2E"}
}

func buildTheme(name string) semanticTheme {
	t := paletteFor(name)
	colors := map[string]string{"text": t.text, "muted": t.muted, "pass": t.pass, "warning": t.warning, "fail": t.fail, "unknown": t.unknown, "stale": t.stale, "title": t.title, "active": t.active}
	t.styles = make(map[string]lipgloss.Style, len(colors)+1)
	for role, color := range colors {
		t.styles[role] = lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Background(lipgloss.Color(t.background)).Bold(role == "title" || role == "active")
	}
	t.styles["selected"] = lipgloss.NewStyle().Foreground(lipgloss.Color(t.text)).Background(lipgloss.Color(t.selected)).Bold(true)
	return t
}

var (
	darkTheme  = buildTheme("dark")
	lightTheme = buildTheme("light")
)

func themeFor(name string) semanticTheme {
	if name == "light" {
		return lightTheme
	}
	return darkTheme
}

func (m Model) styled(s, role string, bold bool) string {
	if !m.Color || m.Theme == "mono" || m.Theme == "" {
		return s
	}
	t := themeFor(m.Theme)
	style := t.styles[role].Bold(bold)
	return style.Render(s)
}

func (m Model) styleLine(s, role string, width int) string {
	if !m.Color || m.Theme == "mono" || m.Theme == "" {
		return s
	}
	t := themeFor(m.Theme)
	return t.styles[role].Width(width).Render(s)
}
