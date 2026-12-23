package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/human-agent65535/modemdeck/internal/siphub"
)

func main() {
	configPath := flag.String("config", "", "owner-only JSON SIP configuration")
	out := flag.String("out", "", "new directory for Asterisk configuration")
	flag.Parse()
	if *configPath == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	config, err := siphub.Load(*configPath)
	if err == nil {
		err = siphub.WriteAsteriskFiles(config, *out)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "SIP configuration:", err)
		os.Exit(1)
	}
	fmt.Println("Generated private PJSIP and dialplan configuration")
}
