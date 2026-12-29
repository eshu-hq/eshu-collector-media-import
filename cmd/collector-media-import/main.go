// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package main

import (
	"context"
	"fmt"
	"os"

	"github.com/eshu-hq/eshu-sdk/runtimecontract/buildinfo"
)

func main() {
	args := os.Args[1:]
	// The SDK helper handles --version/-v; normalize the satellite's
	// -version/version spellings onto --version so all three print.
	if len(args) == 1 && (args[0] == "-version" || args[0] == "version") {
		args = []string{"--version"}
	}
	if handled, err := buildinfo.PrintVersionFlag(
		args, os.Stdout, "eshu-collector-media-import",
	); handled {
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if len(args) > 0 && args[0] == "seed" {
		if err := runSeedCommand(args[1:]); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if isSDKStdio(args) {
		// --sdk-stdio emits strictly canonical JSON logs on stderr via
		// rt.Logger (or the canonical fallback JSON logger before bootstrap),
		// so never append a plain-text exit line here.
		if err := runSDKStdioCommand(context.Background(), args); err != nil {
			os.Exit(1)
		}
		return
	}

	_, _ = fmt.Fprintln(os.Stderr,
		"usage: collector seed --dest <dir> --image-ref <repo@sha256:...> | "+
			"collector --sdk-stdio | collector --version")
	os.Exit(1)
}
