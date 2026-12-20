// Command deussim answers a JSON request, given as an argument, a file or the standard input.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime/pprof"
	"strings"

	"github.com/wowsims/wotlk/sim/classless"
)

func main() {
	classless.RegisterClassless()

	var text []byte
	var err error
	switch {
	case len(os.Args) < 2 || os.Args[1] == "-":
		text, err = io.ReadAll(os.Stdin)
	case strings.HasPrefix(strings.TrimSpace(os.Args[1]), "{"):
		text = []byte(os.Args[1])
	default:
		text, err = os.ReadFile(os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if name := os.Getenv("DEUSSIM_PROFILE"); name != "" {
		file, _ := os.Create(name)
		_ = pprof.StartCPUProfile(file)
		defer pprof.StopCPUProfile()
	}

	simulator := &classless.Simulator{Progress: func(message string, done float64) {
		fmt.Fprintf(os.Stderr, "%3.0f%% %s\n", 100*done, message)
	}}
	fmt.Println(string(simulator.RunJSON(text)))
}
