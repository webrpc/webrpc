// Command hidden serves the Hidden service (../../hidden.json), whose
// arguments and outputs with json = - are on the wire only as REST params,
// and, with -client -url=..., calls a server of it and checks the results.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

type hiddenImpl struct{}

func (hiddenImpl) Echo(ctx context.Context, name string, secret string, token *string, count uint32, at time.Time, box *Box, tags []string, mode Mode) (string, string, error) {
	tokenText := "<nil>"
	if token != nil {
		tokenText = *token
	}
	boxText := "<nil>"
	if box != nil {
		boxText = fmt.Sprint(box.Id)
	}
	return fmt.Sprintf("name=%s secret=%q token=%s count=%d at=%s box=%s tags=%v mode=%s", name, secret, tokenText, count, at.UTC().Format(time.RFC3339), boxText, tags, mode), "never sent", nil
}

func (hiddenImpl) Update(ctx context.Context, id uint64, name string, secret string) (string, error) {
	return fmt.Sprintf("id=%d name=%s secret=%q", id, name, secret), nil
}

func (hiddenImpl) Find(ctx context.Context, name string, secret *string) (string, error) {
	if secret == nil {
		return fmt.Sprintf("name=%s secret=<nil>", name), nil
	}
	return fmt.Sprintf("name=%s secret=%s", name, *secret), nil
}

func check(got, want string) error {
	if got != want {
		return fmt.Errorf("got %q, want %q", got, want)
	}
	return nil
}

func runClient(url string) error {
	ctx := context.Background()
	client := NewHiddenClient(url, &http.Client{Timeout: 10 * time.Second})
	token := "t"
	echo, hidden, err := client.Echo(ctx, "n", "s", &token, 5, time.Now(), &Box{Id: 1}, []string{"x"}, Mode_OFF)
	if err != nil {
		return fmt.Errorf("Echo: %w", err)
	}
	if err := check(echo, `name=n secret="" token=<nil> count=0 at=0001-01-01T00:00:00Z box=<nil> tags=[] mode=ON`); err != nil {
		return fmt.Errorf("Echo: %w", err)
	}
	if hidden != "" {
		return fmt.Errorf("Echo: the json = - output was sent: %q", hidden)
	}
	updated, err := client.Update(ctx, 7, "n", "s")
	if err != nil {
		return fmt.Errorf("Update: %w", err)
	}
	if err := check(updated, `id=7 name=n secret=""`); err != nil {
		return fmt.Errorf("Update: %w", err)
	}
	secret := "s"
	for _, tc := range []struct {
		secret *string
		want   string
	}{{&secret, "name=n secret=s"}, {nil, "name=n secret=<nil>"}} {
		found, err := client.Find(ctx, "n", tc.secret)
		if err != nil {
			return fmt.Errorf("Find: %w", err)
		}
		if err := check(found, tc.want); err != nil {
			return fmt.Errorf("Find: %w", err)
		}
	}
	return nil
}

func main() {
	port := flag.Int("port", 9999, "listen port")
	isClient := flag.Bool("client", false, "run as client")
	url := flag.String("url", "", "server URL in client mode")
	flag.Parse()

	if *isClient {
		if err := runClient(*url); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("GO HIDDEN CLIENT OK")
		return
	}
	log.Fatal(http.ListenAndServe(fmt.Sprintf("127.0.0.1:%d", *port), NewHiddenServer(hiddenImpl{})))
}
