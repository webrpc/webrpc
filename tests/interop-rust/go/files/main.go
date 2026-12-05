// Command files serves the Files service (../../files.ridl) and, with -client -url=...,
// calls a Files server and checks every upload shape, filename, byte payload, and order.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/go-cmp/cmp"
)

func readEcho(f *WebrpcFile) (*FileEcho, error) {
	if f == nil || f.Body == nil {
		return nil, nil
	}
	defer f.Body.Close()
	data, err := io.ReadAll(f.Body)
	if err != nil {
		return nil, err
	}
	return &FileEcho{
		Name:    f.Name,
		Content: data,
	}, nil
}

func makeFile(name string, data []byte) *WebrpcFile {
	return &WebrpcFile{
		Name:        name,
		ContentType: "application/octet-stream",
		Size:        int64(len(data)),
		Body:        io.NopCloser(bytes.NewReader(data)),
	}
}

type filesServerImpl struct{}

func (s *filesServerImpl) UploadSuccinct(ctx context.Context, req SuccinctUploadRequest) (*SuccinctUploadResponse, error) {
	primary, err := readEcho(req.Primary)
	if err != nil {
		return nil, err
	}
	var optional *FileEcho
	if req.Optional != nil {
		echo, err := readEcho(req.Optional)
		if err == nil {
			optional = echo
		} else if !strings.Contains(err.Error(), "is missing") {
			return nil, err
		}
	}
	extras := make([]*FileEcho, 0, len(req.Extras))
	for _, f := range req.Extras {
		echo, err := readEcho(f)
		if err != nil {
			return nil, err
		}
		extras = append(extras, echo)
	}
	return &SuccinctUploadResponse{
		Label:    req.Label,
		Count:    req.Count,
		Primary:  primary,
		Optional: optional,
		Extras:   extras,
	}, nil
}

func (s *filesServerImpl) UploadWrapped(ctx context.Context, wrapper *Wrapper) (string, *FileEcho, error) {
	if wrapper == nil {
		return "", nil, ErrWebrpcBadRequest
	}
	doc, err := readEcho(wrapper.Doc)
	if err != nil {
		return "", nil, err
	}
	return wrapper.Tag, doc, nil
}

func (s *filesServerImpl) UploadOptional(ctx context.Context, note string, data *WebrpcFile) (string, *FileEcho, error) {
	if data == nil {
		return note, nil, nil
	}
	echo, err := readEcho(data)
	if err != nil {
		return "", nil, err
	}
	return note, echo, nil
}

func (s *filesServerImpl) UploadOptionalList(ctx context.Context, files []*WebrpcFile) ([]*FileEcho, error) {
	out := make([]*FileEcho, 0, len(files))
	for _, f := range files {
		echo, err := readEcho(f)
		if err != nil {
			return nil, err
		}
		out = append(out, echo)
	}
	return out, nil
}

func runClient(url string) error {
	ctx := context.Background()
	client := NewFilesClient(url, &http.Client{Timeout: 10 * time.Second})

	// 1. Succinct upload with renamed primaryFile, non-ASCII filename, binary bytes,
	// optional present, and two same-length distinct extras to catch swaps/corruption.
	resp, err := client.UploadSuccinct(ctx, SuccinctUploadRequest{
		Label:    "pack-1",
		Count:    2,
		Primary:  makeFile("résumé-primary.bin", []byte("primary\x00\xff")),
		Optional: makeFile("opt.bin", []byte("opt")),
		Extras: []*WebrpcFile{
			makeFile("e1.bin", []byte("alpha")),
			makeFile("e2.bin", []byte("bravo")),
		},
	})
	if err != nil {
		return fmt.Errorf("UploadSuccinct(full): %w", err)
	}
	wantFull := &SuccinctUploadResponse{
		Label:    "pack-1",
		Count:    2,
		Primary:  &FileEcho{Name: "résumé-primary.bin", Content: []byte("primary\x00\xff")},
		Optional: &FileEcho{Name: "opt.bin", Content: []byte("opt")},
		Extras: []*FileEcho{
			{Name: "e1.bin", Content: []byte("alpha")},
			{Name: "e2.bin", Content: []byte("bravo")},
		},
	}
	if diff := cmp.Diff(wantFull, resp); diff != "" {
		return fmt.Errorf("UploadSuccinct(full) diff (-want +got):\n%s", diff)
	}

	// 2. Succinct upload with optional absent and 0 extras.
	resp, err = client.UploadSuccinct(ctx, SuccinctUploadRequest{
		Label:   "pack-2",
		Count:   0,
		Primary: makeFile("p.bin", []byte("1234")),
		Extras:  []*WebrpcFile{},
	})
	if err != nil {
		return fmt.Errorf("UploadSuccinct(minimal): %w", err)
	}
	wantMin := &SuccinctUploadResponse{
		Label:    "pack-2",
		Count:    0,
		Primary:  &FileEcho{Name: "p.bin", Content: []byte("1234")},
		Optional: nil,
		Extras:   []*FileEcho{},
	}
	if diff := cmp.Diff(wantMin, resp); diff != "" {
		return fmt.Errorf("UploadSuccinct(minimal) diff (-want +got):\n%s", diff)
	}

	// 3. Non-succinct upload with struct argument containing renamed docFile + non-ASCII name.
	tag, doc, err := client.UploadWrapped(ctx, &Wrapper{
		Tag: "wrapped",
		Doc: makeFile("résumé-doc.bin", []byte("wrapped\x00bytes")),
	})
	if err != nil {
		return fmt.Errorf("UploadWrapped: %w", err)
	}
	wantDoc := &FileEcho{Name: "résumé-doc.bin", Content: []byte("wrapped\x00bytes")}
	if tag != "wrapped" || cmp.Diff(wantDoc, doc) != "" {
		return fmt.Errorf("UploadWrapped mismatch: tag=%q diff=%s", tag, cmp.Diff(wantDoc, doc))
	}

	// 4. Optional file argument: present and absent.
	note, echo, err := client.UploadOptional(ctx, "with", makeFile("f.bin", []byte("hello")))
	if err != nil {
		return fmt.Errorf("UploadOptional(present): %w", err)
	}
	wantOpt := &FileEcho{Name: "f.bin", Content: []byte("hello")}
	if note != "with" || cmp.Diff(wantOpt, echo) != "" {
		return fmt.Errorf("UploadOptional(present) mismatch: note=%q diff=%s", note, cmp.Diff(wantOpt, echo))
	}

	note, echo, err = client.UploadOptional(ctx, "without", nil)
	if err != nil {
		return fmt.Errorf("UploadOptional(absent): %w", err)
	}
	if note != "without" || echo != nil {
		return fmt.Errorf("UploadOptional(absent) mismatch: note=%q echo=%+v", note, echo)
	}

	// 5. Optional []file argument: nil (omitted declaration), empty, and two same-length distinct files.
	gotList, err := client.UploadOptionalList(ctx, nil)
	if err != nil {
		return fmt.Errorf("UploadOptionalList(nil): %w", err)
	}
	if len(gotList) != 0 {
		return fmt.Errorf("UploadOptionalList(nil) mismatch: got %+v", gotList)
	}

	gotList, err = client.UploadOptionalList(ctx, []*WebrpcFile{})
	if err != nil {
		return fmt.Errorf("UploadOptionalList(empty): %w", err)
	}
	if len(gotList) != 0 {
		return fmt.Errorf("UploadOptionalList(empty) mismatch: got %+v", gotList)
	}

	gotList, err = client.UploadOptionalList(ctx, []*WebrpcFile{
		makeFile("a.bin", []byte("1111")),
		makeFile("b.bin", []byte("2222")),
	})
	if err != nil {
		return fmt.Errorf("UploadOptionalList(2): %w", err)
	}
	wantList := []*FileEcho{
		{Name: "a.bin", Content: []byte("1111")},
		{Name: "b.bin", Content: []byte("2222")},
	}
	if diff := cmp.Diff(wantList, gotList); diff != "" {
		return fmt.Errorf("UploadOptionalList(2) diff (-want +got):\n%s", diff)
	}

	fmt.Println("GO FILES CLIENT -> SERVER OK")
	return nil
}

func main() {
	port := flag.Int("port", 9999, "listen port (0 for ephemeral)")
	addrFile := flag.String("addr-file", "", "write bound host:port to this file after listen succeeds")
	isClient := flag.Bool("client", false, "run as client")
	url := flag.String("url", "", "server URL in client mode")
	flag.Parse()

	if *isClient {
		if *url == "" {
			fmt.Fprintln(os.Stderr, "-url is required with -client")
			os.Exit(1)
		}
		if err := runClient(*url); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
			os.Exit(1)
		}
		return
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	bound := ln.Addr().String()
	if *addrFile != "" {
		tmp := *addrFile + ".tmp"
		if err := os.WriteFile(tmp, []byte(bound+"\n"), 0600); err != nil {
			log.Fatal(err)
		}
		if err := os.Rename(tmp, *addrFile); err != nil {
			log.Fatal(err)
		}
	}
	log.Printf("serving Files at http://%s", bound)
	if err := http.Serve(ln, NewFilesServer(&filesServerImpl{})); err != nil {
		log.Fatal(err)
	}
}
