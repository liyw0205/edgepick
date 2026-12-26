module github.com/liyw0205/edgepick/shells/windows

go 1.26.0

require (
	github.com/liyw0205/edgepick v0.0.0
	github.com/wailsapp/go-webview2 v1.0.23
	golang.org/x/sys v0.50.0
)

require github.com/jchv/go-winloader v0.0.0-20210711035445-715c2860da7e // indirect

replace github.com/liyw0205/edgepick => ../..
