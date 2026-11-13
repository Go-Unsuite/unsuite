// Package testutil provides shared support for repository tests.
package testutil

import "flag"

// Update is the shared -update flag value. Test packages import this package
// to accept the flag; only golden tests use its value to regenerate files.
var Update bool

func init() {
	flag.BoolVar(&Update, "update", false, "regenerate golden files")
}
