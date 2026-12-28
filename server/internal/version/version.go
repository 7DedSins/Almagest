// Package version says which build of Almagest is running.
package version

import "runtime"

// Version is "dev" and Commit is "unknown" after a plain "go build".
// The image build replaces both while Go links the program: go build -ldflags "-X ...Commit=9ebc5e1".
// -X works only on a string variable that starts with a fixed text. It does nothing for a const.
var (
	Version = "dev"
	Commit  = "unknown"
)

// Text returns "almagest dev", "commit unknown" and "go1.27.5 linux/arm64", each on its own line.
// GOOS and GOARCH are the system the program was built for, here linux and arm64.
func Text() string {
	return "almagest " + Version + "\ncommit " + Commit + "\n" + runtime.Version() + " " + runtime.GOOS + "/" + runtime.GOARCH + "\n"
}
