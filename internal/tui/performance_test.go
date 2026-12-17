package tui

import (
	"fmt"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func BenchmarkFleetRendering(b *testing.B) {
	for _, n := range []int{50, 250, 1000} {
		rows := DemoRows(n)
		b.Run(fmt.Sprintf("initial/%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				m := New(rows)
				m.Width, m.Height = 120, 40
				_ = m.View()
			}
		})
		b.Run(fmt.Sprintf("frame/%d", n), func(b *testing.B) {
			m := New(rows)
			m.Width, m.Height = 120, 40
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = m.View()
			}
		})
	}
}

func BenchmarkFleetInteractions(b *testing.B) {
	for _, n := range []int{50, 250, 1000} {
		rows := DemoRows(n)
		b.Run(fmt.Sprintf("navigate/%d", n), func(b *testing.B) {
			m := New(rows)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m.UpdateKey("down")
			}
		})
		b.Run(fmt.Sprintf("filter/%d", n), func(b *testing.B) {
			m := New(rows)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m.Filter = "cluster-0"
				_ = m.Visible()
				m.Filter = "cluster-1"
				_ = m.Visible()
			}
		})
		b.Run(fmt.Sprintf("sort/%d", n), func(b *testing.B) {
			m := New(rows)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m.UpdateKey("s")
				_ = m.Visible()
			}
		})
		b.Run(fmt.Sprintf("resize/%d", n), func(b *testing.B) {
			m := New(rows)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				width := 80
				if i%2 == 0 {
					width = 120
				}
				updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
				m = updated.(Model)
			}
		})
	}
}
