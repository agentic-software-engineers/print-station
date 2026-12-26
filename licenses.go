// Package printstation holds the licenses of Print Station and of the works it contains, as part of the program.
package printstation

import _ "embed"

//go:embed LICENSE
var own string

//go:embed THIRD_PARTY_LICENSES.txt
var others string

// Licenses is the text of every license, first the one of Print Station itself.
func Licenses() string { return own + "\n" + others }
