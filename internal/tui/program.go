package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"strings"
)

func (m Model) Init() tea.Cmd { return nil }
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width = v.Width
		m.Height = v.Height
	case tea.KeyMsg:
		key := v.String()
		if strings.HasPrefix(m.Filter, "\x00") {
			if key == "enter" {
				m.Filter = m.Filter[1:]
			} else if key == "esc" {
				m.Filter = ""
			} else if key == "backspace" || key == "ctrl+h" {
				if len(m.Filter) > 1 {
					m.Filter = m.Filter[:len(m.Filter)-1]
				}
			} else if len(key) == 1 {
				m.Filter += key
			}
			return m, nil
		}
		if key == "/" {
			m.Filter = "\x00"
			return m, nil
		}
		if key == "enter" && len(m.Visible()) > 0 {
			m.Screen = "Detail"
			return m, nil
		}
		if key == "esc" && m.Screen == "Detail" {
			m.Screen = "Fleet"
			return m, nil
		}
		switch key {
		case "f1":
			key = "1"
		case "f2":
			key = "2"
		case "f3":
			key = "3"
		case "f4":
			key = "4"
		case "f5":
			key = "5"
		case "f6":
			key = "6"
		case "f7":
			key = "7"
		case "f8":
			key = "8"
		}
		m.UpdateKey(key)
		if m.Quit {
			return m, tea.Quit
		}
	}
	return m, nil
}
func Run(m Model) error { _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); return err }
