module switcher

go 1.25

require (
	golang.org/x/sys v0.0.0
	golang.org/x/term v0.0.0
)

replace (
	golang.org/x/sys => ./third_party/sys
	golang.org/x/term => ./third_party/term
)
