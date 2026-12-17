package tui

type screenLayout struct {
	Width, Height                                     int
	HeaderRows, ToolbarRows, FooterRows, ViewportRows int
	NavigationRows                                    int
}

func calculateLayout(width, height int) screenLayout {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	l := screenLayout{Width: width, Height: height}
	// The app title, fleet summary, and contextual toolbar stay fixed.
	l.HeaderRows, l.ToolbarRows = 2, 1
	if width < 104 {
		l.NavigationRows = 2
		l.FooterRows = l.NavigationRows + 2 // commands and status
	} else {
		l.NavigationRows = 1
		l.FooterRows = l.NavigationRows + 2
	}
	if height < l.HeaderRows+l.ToolbarRows+l.FooterRows {
		l.HeaderRows = min(1, height)
		l.ToolbarRows = 0
		l.FooterRows = min(1, max(0, height-l.HeaderRows))
		l.NavigationRows = 0
	}
	l.ViewportRows = height - l.HeaderRows - l.ToolbarRows - l.FooterRows
	if l.ViewportRows < 0 {
		l.ViewportRows = 0
	}
	return l
}
