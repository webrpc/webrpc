package main

import (
	"bytes"
	"context"
	"encoding/json"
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

	// encoding/json writes these nested byte lists as base64 strings.
	ok, err := client.NestedBytes(ctx, map[string][]uint8{"one": {0, 255}}, []Octets{{0, 255}, {}})
	if err != nil || !ok {
		fmt.Fprintf(os.Stderr, "NestedBytes: ok=%v err=%v\n", ok, err)
		os.Exit(1)
	}

	// Generated Go client with nil optional args (omitempty omits the keys on the wire).
	hasOpt, hasItem, hasNote, err := client.Optional(ctx, "hello", nil, nil, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Optional(nil, nil, nil): %v\n", err)
		os.Exit(1)
	}
	if hasOpt || hasItem || hasNote {
		fmt.Fprintf(os.Stderr, "Optional(nil, nil, nil): got (%v, %v, %v), want (false, false, false)\n", hasOpt, hasItem, hasNote)
		os.Exit(1)
	}

	// Optional scalar arg nil, optional struct present with nil optional field.
	hasOpt, hasItem, hasNote, err = client.Optional(ctx, "hello", nil, &Item{Id: 7, Note: nil}, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Optional(nil, &Item{7, nil}, nil): %v\n", err)
		os.Exit(1)
	}
	if hasOpt || !hasItem || hasNote {
		fmt.Fprintf(os.Stderr, "Optional(nil, &Item{7, nil}, nil): got (%v, %v, %v), want (false, true, false)\n", hasOpt, hasItem, hasNote)
		os.Exit(1)
	}

	// Optional args populated.
	opt := "present"
	note := "memo"
	hasOpt, hasItem, hasNote, err = client.Optional(ctx, "hello", &opt, &Item{Id: 7, Note: &note}, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Optional(&opt, &Item{7, &note}, nil): %v\n", err)
		os.Exit(1)
	}
	if !hasOpt || !hasItem || !hasNote {
		fmt.Fprintf(os.Stderr, "Optional(&opt, &Item{7, &note}, nil): got (%v, %v, %v), want (true, true, true)\n", hasOpt, hasItem, hasNote)
		os.Exit(1)
	}

	// Explicit null for optional args and optional struct fields (as sent by Go clients without omitempty).
	for _, tc := range []struct {
		name     string
		body     string
		wantOpt  bool
		wantItem bool
		wantNote bool
	}{
		{"explicit null optional args", `{"req":"hello","opt":null,"item":null,"aliased":null}`, false, false, false},
		{"explicit null optional struct field", `{"req":"hello","opt":null,"item":{"id":7,"note":null}}`, false, true, false},
		{"explicit null inside aliased struct", `{"req":"hello","aliased":{"id":7,"note":null}}`, false, false, false},
	} {
		resp, err := http.Post(*url+"/rpc/Validate/Optional", "application/json", bytes.NewBufferString(tc.body))
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", tc.name, err)
			os.Exit(1)
		}
		var out struct {
			HasOpt  bool `json:"hasOpt"`
			HasItem bool `json:"hasItem"`
			HasNote bool `json:"hasNote"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			resp.Body.Close()
			fmt.Fprintf(os.Stderr, "%s: decode: %v\n", tc.name, err)
			os.Exit(1)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			fmt.Fprintf(os.Stderr, "%s: status %d, want 200\n", tc.name, resp.StatusCode)
			os.Exit(1)
		}
		if out.HasOpt != tc.wantOpt || out.HasItem != tc.wantItem || out.HasNote != tc.wantNote {
			fmt.Fprintf(os.Stderr, "%s: got (%v, %v, %v), want (%v, %v, %v)\n",
				tc.name, out.HasOpt, out.HasItem, out.HasNote, tc.wantOpt, tc.wantItem, tc.wantNote)
			os.Exit(1)
		}
	}
}
