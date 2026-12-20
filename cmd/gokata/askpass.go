package main

import (
	"fmt"
	"os"

	"github.com/denisaditya0/gokata/workspace"
)

// runAskpass answers git's credential prompt. Git runs this binary through
// GIT_ASKPASS and passes the prompt as the only argument.
func runAskpass(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "askpass: expected one prompt argument")
		return 2
	}
	value, err := workspace.Askpass(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "askpass: %v\n", err)
		return 1
	}
	fmt.Println(value)
	return 0
}
