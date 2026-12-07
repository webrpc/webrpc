package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
)

func main() {
	url := flag.String("url", "", "server URL")
	flag.Parse()
	if *url == "" {
		fmt.Fprintln(os.Stderr, "-url is required")
		os.Exit(2)
	}

	ctx := context.Background()
	client := NewValidateClient(*url, &http.Client{})

	// Optional args set to nil: Go marshals {"req":"hello","opt":null,"item":null}.
	hasOpt, hasItem, hasNote, err := client.Optional(ctx, "hello", nil, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Optional(nil, nil): %v\n", err)
		os.Exit(1)
	}
	if hasOpt || hasItem || hasNote {
		fmt.Fprintf(os.Stderr, "Optional(nil, nil): got (%v, %v, %v), want (false, false, false)\n", hasOpt, hasItem, hasNote)
		os.Exit(1)
	}

	// Optional scalar arg nil, optional struct present with nil optional field.
	hasOpt, hasItem, hasNote, err = client.Optional(ctx, "hello", nil, &Item{Id: 7, Note: nil})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Optional(nil, &Item{7, nil}): %v\n", err)
		os.Exit(1)
	}
	if hasOpt || !hasItem || hasNote {
		fmt.Fprintf(os.Stderr, "Optional(nil, &Item{7, nil}): got (%v, %v, %v), want (false, true, false)\n", hasOpt, hasItem, hasNote)
		os.Exit(1)
	}

	// Both optional args populated.
	opt := "present"
	note := "memo"
	hasOpt, hasItem, hasNote, err = client.Optional(ctx, "hello", &opt, &Item{Id: 7, Note: &note})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Optional(&opt, &Item{7, &note}): %v\n", err)
		os.Exit(1)
	}
	if !hasOpt || !hasItem || !hasNote {
		fmt.Fprintf(os.Stderr, "Optional(&opt, &Item{7, &note}): got (%v, %v, %v), want (true, true, true)\n", hasOpt, hasItem, hasNote)
		os.Exit(1)
	}
}
