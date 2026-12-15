module topictree

go 1.26.0

// The runtime defaults stay those of the Go version this module named before
// golang.org/x/text asked for 1.26, so the commands behave as they did.
godebug default=go1.22

require (
	go.yaml.in/yaml/v3 v3.0.6
	golang.org/x/sys v0.51.0
	golang.org/x/term v0.49.0
	golang.org/x/text v0.43.0
)
