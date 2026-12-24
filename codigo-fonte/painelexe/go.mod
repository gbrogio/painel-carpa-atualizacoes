module painelcarpaexe

go 1.26.0

require (
	github.com/jchv/go-webview2 v0.0.0
	github.com/pdfcpu/pdfcpu v0.9.1
	golang.org/x/text v0.21.0
)

require (
	github.com/hhrutter/lzw v1.0.0 // indirect
	github.com/hhrutter/tiff v1.0.1 // indirect
	github.com/jchv/go-winloader v0.0.0 // indirect
	github.com/mattn/go-runewidth v0.0.16 // indirect
	github.com/pkg/errors v0.9.1 // indirect
	github.com/rivo/uniseg v0.4.7 // indirect
	golang.org/x/image v0.23.0 // indirect
	golang.org/x/sys v0.0.0 // indirect
	gopkg.in/yaml.v2 v2.4.0 // indirect
)

replace (
	github.com/hhrutter/lzw => ../vendor-src/lzw
	github.com/hhrutter/tiff => ../vendor-src/tiff
	github.com/jchv/go-webview2 => ../vendor-src/go-webview2
	github.com/jchv/go-winloader => ../vendor-src/go-winloader
	github.com/mattn/go-runewidth => ../vendor-src/go-runewidth
	github.com/pdfcpu/pdfcpu => ../vendor-src/pdfcpu
	github.com/pkg/errors => ../vendor-src/errors
	github.com/rivo/uniseg => ../vendor-src/uniseg
	golang.org/x/image => ../vendor-src/image
	golang.org/x/sys => ../vendor-src/sys
	golang.org/x/text => ../vendor-src/text
	gopkg.in/yaml.v2 => ../vendor-src/yaml
)
