// Command unsuite-vet exposes unsuite's analysis pass for go vet -vettool.
package main

import (
	"crypto/sha256"
	"fmt"
	"github.com/Go-Unsuite/unsuite/analyzer"
	"golang.org/x/tools/go/analysis/singlechecker"
	"io"
	"os"
)

func main() {
	// x/tools prints the full executable path in its version protocol.
	// Go parses that output by whitespace, so use a stable name even when
	// the executable lives under a directory containing spaces.
	if len(os.Args) == 2 && os.Args[1] == "-V=full" {
		if err := version(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	singlechecker.Main(analyzer.Analyzer)
}

func version() error {
	name, err := os.Executable()
	if err != nil {
		return fmt.Errorf("vettool executable: %w", err)
	}
	file, err := os.Open(name)
	if err != nil {
		return fmt.Errorf("open vettool: %w", err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return fmt.Errorf("hash vettool: %w", err)
	}
	fmt.Printf("unsuitevet version devel buildID=%x\n", hash.Sum(nil))
	return nil
}
