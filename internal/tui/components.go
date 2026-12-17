package tui

import (
	"fmt"
	"math"
	"strings"
)

func sectionHeader(title string, width int) string {
	if width < 1 {
		return ""
	}
	label := " " + strings.ToUpper(title) + " "
	if len([]rune(label)) >= width {
		return string([]rune(label)[:width])
	}
	return label + strings.Repeat("─", width-len([]rune(label)))
}

func statusRole(state string) string {
	switch strings.ToUpper(strings.TrimSpace(state)) {
	case "PASS", "SUCCESS", "OK", "CONSISTENT":
		return "pass"
	case "WARNING", "WARN", "AT RISK":
		return "warning"
	case "FAIL", "ERROR", "OVERDUE", "CONFLICT", "MISSED", "SATURATED", "OVERSUBSCRIBED":
		return "fail"
	case "STALE":
		return "stale"
	case "UNKNOWN", "NOT VERIFIED", "NOT EVALUATED", "N/A":
		return "unknown"
	default:
		return "text"
	}
}

func (m Model) statusBadge(state string) string {
	label := strings.ToUpper(strings.TrimSpace(sanitizeTerminal(state)))
	if label == "" {
		label = "UNKNOWN"
	}
	return m.styled("["+label+"]", statusRole(label), true)
}

func (m Model) backupTypeBadge(typ string) string {
	name := strings.ToUpper(typ)
	role := map[string]string{"FULL": "title", "DIFF": "warning", "DIFFERENTIAL": "warning", "INCR": "active", "INCREMENTAL": "active"}[name]
	if role == "" {
		role = "unknown"
	}
	return m.styled("["+name+"]", role, true)
}

func progressBar(value, total, width int) string {
	if width < 1 {
		return ""
	}
	if total < 1 {
		return strings.Repeat("░", width)
	}
	filled := max(0, min(width, value*width/total))
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

func sparkline(values []float64, width int, monochrome bool) string {
	if width < 1 || len(values) < 2 {
		return "insufficient history"
	}
	values = values[max(0, len(values)-width):]
	lo, hi := values[0], values[0]
	for _, v := range values[1:] {
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	if hi == lo {
		hi = lo + 1
	}
	levels := []rune("▁▂▃▄▅▆▇█")
	if monochrome {
		levels = []rune("._-:=+*#")
	}
	out := make([]rune, len(values))
	for i, v := range values {
		level := int(math.Round((v - lo) / (hi - lo) * float64(len(levels)-1)))
		out[i] = levels[max(0, min(len(levels)-1, level))]
	}
	return string(out)
}

func scrollIndicator(first, last, total int) string {
	if total == 0 {
		return "0 items"
	}
	if last > total {
		last = total
	}
	return fmt.Sprintf("%d–%d of %d", max(1, first), max(0, last), total)
}

func wrapWords(s string, width int) []string {
	if width < 1 {
		return []string{""}
	}
	out := []string{}
	for _, paragraph := range strings.Split(s, "\n") {
		words := strings.Fields(paragraph)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		line := ""
		for _, word := range words {
			for len([]rune(word)) > width {
				if line != "" {
					out = append(out, line)
					line = ""
				}
				runes := []rune(word)
				out = append(out, string(runes[:width]))
				word = string(runes[width:])
			}
			if line == "" {
				line = word
			} else if len([]rune(line))+1+len([]rune(word)) <= width {
				line += " " + word
			} else {
				out = append(out, line)
				line = word
			}
		}
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}
