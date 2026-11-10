package main

import (
	"fmt"
	"io"
	"os"
)

func run(w io.Writer) {
	fmt.Fprintln(w, "unsuite")
}

func main() {
	run(os.Stdout)
}
