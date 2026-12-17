package tui

type screenLayout struct {
	Width, Height                                     int
	HeaderRows, ToolbarRows, FooterRows, ViewportRows int
}

func calculateLayout(width, height int) screenLayout {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	l := screenLayout{Width: width, Height: height}
	switch {
	case height >= 8:
		l.HeaderRows, l.ToolbarRows, l.FooterRows = 2, 1, 3
	case height >= 5:
		l.HeaderRows, l.ToolbarRows, l.FooterRows = 1, 1, 2
	case height >= 3:
		l.HeaderRows, l.FooterRows = 1, 1
	default:
		l.FooterRows = 0
	}
	l.ViewportRows = height - l.HeaderRows - l.ToolbarRows - l.FooterRows
	if l.ViewportRows < 0 {
		l.ViewportRows = 0
	}
	return l
}
