// Command wire serves the Wire service (../../wire.ridl) and the ArgMeta service
// (../../argmeta.json) and, with -client -url=..., calls a server of both and
// checks the round-trip results.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"math/big"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/webrpc/webrpc/tests/interop-rust/go/wire/argmeta"
)

// largeCode is an error code above 32 bits. WebRPCError.Code is an int, so
// only a platform with a 64-bit int can send or receive it.
const largeCode int64 = 8589934592

type wireServerImpl struct{}

func (s *wireServerImpl) GetZero(ctx context.Context) (*WireTypes, error) {
	// Zero WireTypes: nil slices, maps and struct pointers go out as JSON null.
	// The enums are left unset. Kind goes out as its member with the value 0;
	// Country (string-backed) and Level (no member with the value 0) go out as
	// "", which the Rust client reads as their first member.
	return &WireTypes{}, nil
}

func (s *wireServerImpl) Echo(ctx context.Context, wire *WireTypes) (*WireTypes, error) {
	return wire, nil
}

func (s *wireServerImpl) EchoSuccinct(ctx context.Context, req EchoRequest) (*EchoResponse, error) {
	if req.Wire != nil && req.Wire.S == "nil" {
		return nil, nil
	}
	return &EchoResponse{Wire: req.Wire}, nil
}

func (s *wireServerImpl) Fail(ctx context.Context, code int64) error {
	if code == 1000 {
		return ErrWireNotFound.WithCause(errors.New("wire not found"))
	}
	if int64(int(code)) != code {
		// A 32-bit int: the Rust client skips its large-code check on this name.
		return WebRPCError{
			Name:       "CodeTooLargeForInt",
			Message:    "the code does not fit in int on this platform",
			HTTPStatus: 400,
		}
	}
	return WebRPCError{
		Name:       "CustomError",
		Code:       int(code),
		Message:    "custom error",
		Cause:      fmt.Sprintf("code %d", code),
		HTTPStatus: 400,
	}
}

func (s *wireServerImpl) New(ctx context.Context, t *T, node *Node) (*T, *Node, error) {
	return t, node, nil
}

// argMetaServerImpl serves ArgMeta, whose arguments and return values have
// json metas: the JSON names differ from the schema names.
type argMetaServerImpl struct{}

func (s *argMetaServerImpl) Rename(ctx context.Context, userId uint64, note *string, pair *argmeta.Pair) (string, uint32, *argmeta.Pair, error) {
	n := "-"
	if note != nil {
		n = *note
	}
	return fmt.Sprintf("%d:%s", userId, n), uint32(len(n)), pair, nil
}

func (s *argMetaServerImpl) One(ctx context.Context, firstName string) (string, error) {
	return firstName + "!", nil
}

func populatedWireTypes() *WireTypes {
	ts, err := time.Parse(time.RFC3339Nano, "2026-12-05T08:00:00.123456789Z")
	if err != nil {
		panic(err)
	}
	bigVal, ok := new(big.Int).SetString("-123456789012345678901234567890", 10)
	if !ok {
		panic("bad bigint")
	}
	optInt := int64(0)
	optStr := "present"
	return &WireTypes{
		B:       true,
		By:      7,
		U8:      8,
		U16:     16,
		U32:     32,
		U64:     math.MaxUint64,
		U:       100,
		I8:      -8,
		I16:     -16,
		I32:     -32,
		I64:     math.MinInt64,
		I:       -100,
		F32:     1.5,
		F64:     0.30000000000000004,
		S:       "hello-wire",
		Big:     BigInt(*bigVal),
		Ts:      ts,
		AnyVal:  map[string]any{"nested": []any{float64(1), true, "ok"}},
		NullVal: struct{}{},
		Kind:    KindAdmin,
		Country: CountryUs,
		Level:   LevelHigh,
		EnumMap: map[Kind]uint32{
			KindAdmin: 1,
			KindUser:  2,
		},
		RawBytes:       []byte{0, 1, 2, 255},
		NestedBytes:    [][]byte{{0, 1, 2, 255}, {}},
		ByteAliasList:  []ByteAlias{0, 1, 2, 255},
		BytesAliasList: []BytesAlias{{0, 1, 2, 255}, {42}},
		ReqList:        []string{"a", "b"},
		ReqMap:         map[string]uint32{"k1": 10, "k2": 20},
		ReqStruct:      &Item{Id: 42, Name: "forty-two"},
		OptInt:         &optInt,
		OptString:      &optStr,
		OptList:        []string{"x"},
		OptMap:         map[string]uint32{"m": 7},
		OptStruct:      &Item{Id: 9, Name: "nine"},
		TextAlias:      "aliased",
		ItemsAlias:     ItemsAlias{{Id: 3, Name: "three"}},
		ItemAlias:      &Item{Id: 4, Name: "four"},
		Keywords: &Keywords{
			Type:         "t",
			Self:         "s",
			Gen:          "g",
			Match:        "m",
			RenamedField: "r",
		},
		T: &T{V: "tv"},
		Node: &Node{
			Parent:   &Node{Children: []*Node{}},
			Next:     &Node{Children: []*Node{}},
			Children: []*Node{{Children: []*Node{}}},
		},
		Mutual: &MutualA{
			B: &MutualB{
				A: &MutualA{B: nil},
			},
		},
	}
}

func runClient(url string) error {
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 10 * time.Second}
	client := NewWireClient(url, httpClient)

	// GetZero
	zero, err := client.GetZero(ctx)
	if err != nil {
		return fmt.Errorf("GetZero: %w", err)
	}
	if zero.Kind != KindAdmin || zero.Country != CountryCa || zero.Level != LevelLow {
		return fmt.Errorf("GetZero enum mismatch: kind=%v country=%q level=%v", zero.Kind, zero.Country, zero.Level)
	}
	if zero.Node == nil || zero.Node.Parent != nil || len(zero.Node.Children) != 0 {
		return fmt.Errorf("GetZero node mismatch: %+v", zero.Node)
	}

	// Echo
	want := populatedWireTypes()
	got, err := client.Echo(ctx, want)
	if err != nil {
		return fmt.Errorf("Echo: %w", err)
	}
	bigCmp := cmp.Comparer(func(a, b BigInt) bool {
		return a.String() == b.String()
	})
	if diff := cmp.Diff(want, got, bigCmp); diff != "" {
		return fmt.Errorf("Echo diff (-want +got):\n%s", diff)
	}
	if math.Float64bits(got.F64) != math.Float64bits(want.F64) {
		return fmt.Errorf("Echo f64 bits mismatch: want %x, got %x", math.Float64bits(want.F64), math.Float64bits(got.F64))
	}

	// Echo with the enums unset: Country and Level go out as "", and the Rust
	// server reads each as its first member.
	unset, err := client.Echo(ctx, &WireTypes{})
	if err != nil {
		return fmt.Errorf("Echo with unset enums: %w", err)
	}
	if unset.Kind != KindAdmin || unset.Country != CountryCa || unset.Level != LevelLow {
		return fmt.Errorf("Echo with unset enums mismatch: kind=%v country=%q level=%v", unset.Kind, unset.Country, unset.Level)
	}

	// EchoSuccinct
	sResp, err := client.EchoSuccinct(ctx, EchoRequest{Wire: want})
	if err != nil {
		return fmt.Errorf("EchoSuccinct: %w", err)
	}
	if diff := cmp.Diff(want, sResp.Wire, bigCmp); diff != "" {
		return fmt.Errorf("EchoSuccinct diff (-want +got):\n%s", diff)
	}

	// New
	tGot, nodeGot, err := client.New(ctx, &T{V: "ok"}, &Node{})
	if err != nil {
		return fmt.Errorf("New: %w", err)
	}
	if tGot.V != "ok" || nodeGot.Parent != nil {
		return fmt.Errorf("New mismatch: t=%+v node=%+v", tGot, nodeGot)
	}

	// Fail(1000)
	err = client.Fail(ctx, 1000)
	var rpcErr WebRPCError
	if !errors.As(err, &rpcErr) || rpcErr.Code != ErrWireNotFound.Code {
		return fmt.Errorf("Fail(1000) mismatch: %v", err)
	}

	// Fail with a code above 32 bits, where int can hold it.
	if strconv.IntSize == 64 {
		err = client.Fail(ctx, largeCode)
		if !errors.As(err, &rpcErr) || int64(rpcErr.Code) != largeCode {
			return fmt.Errorf("Fail(%d) mismatch: %v", largeCode, err)
		}
	}

	// ArgMeta: the server sees the arguments only if both sides use the json names.
	meta := argmeta.NewArgMetaClient(url, httpClient)
	note := "hi"
	name, count, pair, err := meta.Rename(ctx, 7, &note, &argmeta.Pair{A: "a"})
	if err != nil {
		return fmt.Errorf("ArgMeta.Rename: %w", err)
	}
	if name != "7:hi" || count != 2 || pair == nil || pair.A != "a" {
		return fmt.Errorf("ArgMeta.Rename mismatch: name=%q count=%d pair=%+v", name, count, pair)
	}
	name, count, _, err = meta.Rename(ctx, 8, nil, &argmeta.Pair{})
	if err != nil {
		return fmt.Errorf("ArgMeta.Rename without note: %w", err)
	}
	if name != "8:-" || count != 1 {
		return fmt.Errorf("ArgMeta.Rename without note mismatch: name=%q count=%d", name, count)
	}
	fullName, err := meta.One(ctx, "Ada")
	if err != nil {
		return fmt.Errorf("ArgMeta.One: %w", err)
	}
	if fullName != "Ada!" {
		return fmt.Errorf("ArgMeta.One mismatch: %q", fullName)
	}

	fmt.Println("GO WIRE CLIENT -> RUST WIRE SERVER OK")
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
	log.Printf("serving Wire and ArgMeta at http://%s", bound)
	mux := http.NewServeMux()
	mux.Handle("/", NewWireServer(&wireServerImpl{}))
	mux.Handle("/rpc/ArgMeta/", argmeta.NewArgMetaServer(&argMetaServerImpl{}))
	if err := http.Serve(ln, mux); err != nil {
		log.Fatal(err)
	}
}
