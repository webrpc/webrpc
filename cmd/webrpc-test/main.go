package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/webrpc/webrpc"
	"github.com/webrpc/webrpc/tests"
	"github.com/webrpc/webrpc/tests/client"
	"github.com/webrpc/webrpc/tests/pathcase"
	"github.com/webrpc/webrpc/tests/server"
	"github.com/webrpc/webrpc/tests/stream"
)

var (
	flags       = flag.NewFlagSet("webrpc-test", flag.ContinueOnError)
	clientFlag  = flags.Bool("client", false, "run client tests")
	serverFlag  = flags.Bool("server", false, "run test server")
	waitFlag    = flags.Bool("waitForServer", false, "wait for server to be ready")
	versionFlag = flags.Bool("version", false, "print version and exit")
	printSchema = flags.Bool("print-schema", false, "obsolete flag (use -printRIDL)") // Obsolete.
	printRIDL   = flags.Bool("printRIDL", false, "print schema in RIDL")
	printJSON   = flags.Bool("printJSON", false, "print schema in JSON")

	// webrpc-test -client -url=http://localhost:9988
	clientFlags    = flag.NewFlagSet("webrpc-test -client", flag.ExitOnError)
	clientUrlFlag      = clientFlags.String("url", "http://localhost:9988", "run client against given server URL")
	clientRestFlag     = clientFlags.Bool("rest", false, "run the REST routes suite (TestApiRest) instead")
	clientPathcaseFlag = clientFlags.Bool("pathcase", false, "run the pathcase suite (PathCase) instead")
	clientStreamFlag   = clientFlags.Bool("stream", false, "run the streaming suite (Stream) instead")
	clientSkipFlag     = clientFlags.String("skip", "", "comma-separated case names to skip: \"files\" for the RPC suite, e.g. PatchItem(nil) for the REST suite")

	// webrpc-test -server -port=9988 -timeout=1m
	serverFlags        = flag.NewFlagSet("webrpc-test -server", flag.ExitOnError)
	serverPortFlag     = serverFlags.Int("port", 9988, "run server at given port")
	serverTimeoutFlag  = serverFlags.Duration("timeout", time.Minute, "exit after given timeout")
	serverRestFlag     = serverFlags.Bool("rest", false, "serve the REST routes suite (TestApiRest) instead")
	serverPathcaseFlag = serverFlags.Bool("pathcase", false, "serve the pathcase suite (PathCase) instead")
	serverStreamFlag   = serverFlags.Bool("stream", false, "serve the streaming suite (Stream) instead")

	// webrpc-test -waitForServer -url=http://localhost:9988 -timeout=1m
	waitFlags       = flag.NewFlagSet("webrpc-test -waitForServer", flag.ExitOnError)
	waitUrlFlag     = waitFlags.String("url", "http://localhost:9988", "run client against given server URL")
	waitTimeoutFlag = waitFlags.Duration("timeout", time.Minute, "exit after given timeout")
	waitStreamFlag  = waitFlags.Bool("stream", false, "wait for the streaming suite server (Stream) instead")
)

func main() {
	if len(os.Args) >= 2 {
		if err := flags.Parse(os.Args[1:2]); err != nil {
			os.Exit(1)
		}
	}

	switch {
	case *versionFlag:
		fmt.Println("webrpc-test", webrpc.VERSION)

	case *printRIDL, *printSchema:
		fmt.Println(tests.GetRIDLSchema())

	case *printJSON:
		fmt.Println(tests.GetJSONSchema())

	case *clientFlag:
		if err := clientFlags.Parse(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		skip := strings.Split(*clientSkipFlag, ",")
		run := func(ctx context.Context, url string) error { return client.RunTests(ctx, url, skip...) }
		switch {
		case *clientPathcaseFlag:
			run = pathcase.RunTests
		case *clientStreamFlag:
			run = stream.RunTests
		case *clientRestFlag:
			run = func(ctx context.Context, url string) error { return client.RunRESTTests(ctx, url, skip...) }
		}
		if err := run(context.Background(), *clientUrlFlag); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

	case *serverFlag:
		if err := serverFlags.Parse(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		type waiter interface{ Wait() error }
		var srv waiter
		var err error
		addr := fmt.Sprintf("0.0.0.0:%v", *serverPortFlag)
		switch {
		case *serverPathcaseFlag:
			srv, err = pathcase.RunTestServer(addr, *serverTimeoutFlag)
		case *serverStreamFlag:
			srv, err = stream.RunTestServer(addr, *serverTimeoutFlag)
		case *serverRestFlag:
			srv, err = server.RunRESTTestServer(addr, *serverTimeoutFlag)
		default:
			srv, err = server.RunTestServer(addr, *serverTimeoutFlag)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		if err := srv.Wait(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

	case *waitFlag:
		if err := waitFlags.Parse(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		start := time.Now()
		wait := client.Wait
		if *waitStreamFlag {
			wait = stream.Wait
		}
		if err := wait(*waitUrlFlag, *waitTimeoutFlag); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		fmt.Fprintf(os.Stdout, "wait: test server ready in %v\n", time.Since(start).Round(time.Millisecond))

	default:
		flags.Usage()
		os.Exit(1)
	}
}
