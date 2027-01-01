package main

import (
	"os"

	"github.com/routis819/z9/internal/hostboot"
	"github.com/routis819/z9/internal/z9fmt"
)

func main() {
	hostboot.InitProcess()
	code := z9fmt.Run(os.Args[1:], hostboot.Stdin(), hostboot.Stdout(), hostboot.Stderr())
	os.Exit(int(code))
}
