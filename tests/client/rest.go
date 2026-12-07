package client

import (
	"context"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"
)

// RunRESTTests runs the TestApiRest REST cases; skip lists case names to leave out.
func RunRESTTests(ctx context.Context, serverURL string, skip ...string) error {
	var errs []error

	api := NewTestApiRestClient(serverURL, &http.Client{})

	// POST /rpc/items — request fields in the JSON body.
	created, err := api.CreateItem(ctx, CreateItemRequest{Item: &Item{Id: 7, Name: "alice"}})
	if err != nil {
		errs = append(errs, fmt.Errorf("CreateItem(): %w", err))
	} else if created.Item == nil || created.Item.Name != "alice" {
		errs = append(errs, fmt.Errorf("CreateItem(): unexpected response %+v", created))
	}

	// GET /rpc/items/{id} — path param plus optional query param.
	details := true
	got, err := api.GetItem(ctx, GetItemRequest{Id: 7, Details: &details})
	if err != nil {
		errs = append(errs, fmt.Errorf("GetItem(): %w", err))
	} else if got.Item == nil || got.Item.Name != "alice (details)" {
		errs = append(errs, fmt.Errorf("GetItem(): unexpected response %+v", got.Item))
	}

	// GET /rpc/items — query params: repeated keys, required scalar, absent optional.
	list, err := api.ListItems(ctx, ListItemsRequest{Tags: []string{"a", "b"}, Limit: 5})
	if err != nil {
		errs = append(errs, fmt.Errorf("ListItems(): %w", err))
	} else {
		wantEcho := "q=false tags=[a b] limit=5"
		found := false
		for _, item := range list.Items {
			if item.Name == wantEcho {
				found = true
			}
		}
		if !found {
			errs = append(errs, fmt.Errorf("ListItems(): echo item %q not found in %+v", wantEcho, list.Items))
		}
	}

	// PUT /rpc/items/{id} — path param plus JSON body (normal form).
	updated, err := api.UpdateItem(ctx, 7, "bob")
	if err != nil {
		errs = append(errs, fmt.Errorf("UpdateItem(): %w", err))
	} else if updated == nil || updated.Name != "bob" {
		errs = append(errs, fmt.Errorf("UpdateItem(): unexpected response %+v", updated))
	}

	// PATCH /rpc/items/{id} — optional body field present.
	name := "carol"
	patched, err := api.PatchItem(ctx, 7, &name)
	if err != nil {
		errs = append(errs, fmt.Errorf("PatchItem(): %w", err))
	} else if patched == nil || patched.Name != "carol" {
		errs = append(errs, fmt.Errorf("PatchItem(): unexpected response %+v", patched))
	}

	// PATCH with absent optional body field keeps the value.
	// Known difference: TS server rejects null for optional args. https://github.com/webrpc/webrpc/issues/523
	if !slices.Contains(skip, "PatchItem(nil)") {
		patched, err = api.PatchItem(ctx, 7, nil)
		if err != nil {
			errs = append(errs, fmt.Errorf("PatchItem(nil): %w", err))
		} else if patched == nil || patched.Name != "carol" {
			errs = append(errs, fmt.Errorf("PatchItem(nil): unexpected response %+v", patched))
		}
	}

	// QUERY /rpc/items/search — the experimental QUERY verb.
	found, err := api.QueryItems(ctx, "carol")
	if err != nil {
		errs = append(errs, fmt.Errorf("QueryItems(): %w", err))
	} else if len(found) != 1 || found[0].Name != "carol" {
		errs = append(errs, fmt.Errorf("QueryItems(): unexpected response %+v", found))
	}

	// GET /rpc/items/echo/params — every scalar query param type round-trips.
	ts := time.Date(2026, 9, 3, 12, 30, 15, 0, time.UTC)
	echo, err := api.EchoParams(ctx, "hello world/&?=", -42, true, 1.5, ts, Status_NOT_AVAILABLE, []string{"x y", "z"}, nil)
	if err != nil {
		errs = append(errs, fmt.Errorf("EchoParams(): %w", err))
	} else {
		want := "str=hello world/&?= num=-42 flag=true fl=1.5 ts=2026-09-03T12:30:15Z status=NOT_AVAILABLE tags=[x y z] opt=<nil>"
		if echo != want {
			errs = append(errs, fmt.Errorf("EchoParams(): got %q, want %q", echo, want))
		}
	}

	// GET /rpc/items/{id}/children/{childId} — multiple path params; the
	// static route /rpc/items/echo/params must win over /rpc/items/{id}/....
	childPath, err := api.GetChild(ctx, 1, 2)
	if err != nil {
		errs = append(errs, fmt.Errorf("GetChild(): %w", err))
	} else if childPath != "/items/1/children/2" {
		errs = append(errs, fmt.Errorf("GetChild(): unexpected response %q", childPath))
	}

	// GET /rpc/items/{id}/status/latest — literal segments after the path
	// param (trailing-literal route): the suffix must match, the param bind.
	status, err := api.GetItemStatus(ctx, 7)
	if err != nil {
		errs = append(errs, fmt.Errorf("GetItemStatus(): %w", err))
	} else if status != "latest status of item 7: carol" {
		errs = append(errs, fmt.Errorf("GetItemStatus(): unexpected response %q", status))
	}

	// A different literal after the param is a different path: 404.
	missResp, err := http.Get(serverURL + "/rpc/items/7/wrong")
	if err != nil {
		errs = append(errs, fmt.Errorf("GET /rpc/items/7/wrong: %w", err))
	} else {
		missResp.Body.Close()
		if missResp.StatusCode != http.StatusNotFound {
			errs = append(errs, fmt.Errorf("GET /rpc/items/7/wrong: expected 404, got %d", missResp.StatusCode))
		}
	}

	// A method without a route keeps the default webrpc dispatch.
	item, err := api.RpcMethod(ctx, 7)
	if err != nil {
		errs = append(errs, fmt.Errorf("RpcMethod(): %w", err))
	} else if item == nil || item.Name != "carol" {
		errs = append(errs, fmt.Errorf("RpcMethod(): unexpected response %+v", item))
	}

	// LookupItem: the client calls the canonical GET /rpc/items/lookup/{id}.
	looked, err := api.LookupItem(ctx, 7)
	if err != nil {
		errs = append(errs, fmt.Errorf("LookupItem(): %w", err))
	} else if looked == nil || looked.Name != "carol" {
		errs = append(errs, fmt.Errorf("LookupItem(): unexpected response %+v", looked))
	}

	// LookupItem alias: the legacy RPC-shaped POST /rpc/TestApiRest/LookupItem.
	resp, err := http.Post(serverURL+"/rpc/TestApiRest/LookupItem", "application/json", strings.NewReader(`{"id": 7}`))
	if err != nil {
		errs = append(errs, fmt.Errorf("POST /rpc/TestApiRest/LookupItem: %w", err))
	} else {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"name":"carol"`) {
			errs = append(errs, fmt.Errorf("POST /rpc/TestApiRest/LookupItem: got %d %s", resp.StatusCode, body))
		}
	}

	// FindItems: the client calls the canonical GET /rpc/items/find?q=...
	foundItems, err := api.FindItems(ctx, "carol")
	if err != nil {
		errs = append(errs, fmt.Errorf("FindItems(): %w", err))
	} else if len(foundItems) != 1 || foundItems[0].Name != "carol" {
		errs = append(errs, fmt.Errorf("FindItems(): unexpected response %+v", foundItems))
	}

	// FindItems alias: QUERY /rpc/items/find reads the JSON body.
	queryReq, err := http.NewRequestWithContext(ctx, "QUERY", serverURL+"/rpc/items/find", strings.NewReader(`{"q": "carol"}`))
	if err != nil {
		errs = append(errs, fmt.Errorf("QUERY /rpc/items/find: %w", err))
	} else {
		queryReq.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(queryReq)
		if err != nil {
			errs = append(errs, fmt.Errorf("QUERY /rpc/items/find: %w", err))
		} else {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"name":"carol"`) {
				errs = append(errs, fmt.Errorf("QUERY /rpc/items/find: got %d %s", resp.StatusCode, body))
			}
		}
	}

	// GET /rpc/items/big/{id}?n=... — bigint path and query params past 64
	// bits, and negative ones, round-trip as decimal text.
	maxU256, _ := new(big.Int).SetString("115792089237316195423570985008687907853269984665640564039457584007913129639935", 10)
	for _, pair := range [][2]*big.Int{{maxU256, big.NewInt(-42)}, {big.NewInt(-7), maxU256}} {
		id, n, err := api.EchoBigInt(ctx, BigInt(*pair[0]), BigInt(*pair[1]))
		if err != nil {
			errs = append(errs, fmt.Errorf("EchoBigInt(%v, %v): %w", pair[0], pair[1], err))
		} else if id.String() != pair[0].String() || n.String() != pair[1].String() {
			errs = append(errs, fmt.Errorf("EchoBigInt(%v, %v): got (%v, %v)", pair[0], pair[1], id.String(), n.String()))
		}
	}

	// A bigint param is an optional '-' and decimal digits; anything else is a 400.
	for _, path := range []string{
		"/rpc/items/big/0x1f?n=1",
		"/rpc/items/big/%2B5?n=1",
		"/rpc/items/big/1?n=1e3",
		"/rpc/items/big/1?n=%2B5",
		"/rpc/items/big/1?n=1_000",
		"/rpc/items/big/1?n=%205",
		"/rpc/items/big/1?n=",
	} {
		resp, err := http.Get(serverURL + path)
		if err != nil {
			errs = append(errs, fmt.Errorf("GET %s: %w", path, err))
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "is not a valid bigint") {
			errs = append(errs, fmt.Errorf("GET %s: expected 400 invalid bigint, got %d %s", path, resp.StatusCode, body))
		}
	}

	// PUT /rpc/items — upsert (declared 200|201): the handler writes the
	// status 201 on create and the declared default 200 on update.
	upserted, err := api.UpsertItem(ctx, &Item{Id: 10, Name: "zoe"})
	if err != nil {
		errs = append(errs, fmt.Errorf("UpsertItem(): %w", err))
	} else if upserted == nil || upserted.Name != "zoe" {
		errs = append(errs, fmt.Errorf("UpsertItem(): unexpected response %+v", upserted))
	}
	for _, id := range []uint64{10, 11} {
		upsertReq, err := http.NewRequestWithContext(ctx, "PUT", serverURL+"/rpc/items", strings.NewReader(fmt.Sprintf(`{"item": {"id": %d, "name": "kiwi"}}`, id)))
		if err != nil {
			errs = append(errs, fmt.Errorf("PUT /rpc/items (%d): %w", id, err))
			continue
		}
		upsertReq.Header.Set("Content-Type", "application/json")
		upsertResp, err := http.DefaultClient.Do(upsertReq)
		if err != nil {
			errs = append(errs, fmt.Errorf("PUT /rpc/items (%d): %w", id, err))
			continue
		}
		body, _ := io.ReadAll(upsertResp.Body)
		upsertResp.Body.Close()
		// Both are declared: the Go server writes 201 on create, the
		// TypeScript server keeps the static default 200.
		if upsertResp.StatusCode != http.StatusOK && upsertResp.StatusCode != http.StatusCreated {
			errs = append(errs, fmt.Errorf("PUT /rpc/items (%d): expected 200 or 201, got %d", id, upsertResp.StatusCode))
		}
		if !strings.Contains(string(body), `"name":"kiwi"`) {
			errs = append(errs, fmt.Errorf("PUT /rpc/items (%d): unexpected body %s", id, body))
		}
	}

	// A routed method answers only on its REST route.
	resp, err = http.Post(serverURL+"/rpc/TestApiRest/GetItem", "application/json", strings.NewReader(`{"id": 7}`))
	if err != nil {
		errs = append(errs, fmt.Errorf("POST /rpc/TestApiRest/GetItem: %w", err))
	} else {
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			errs = append(errs, fmt.Errorf("POST /rpc/TestApiRest/GetItem: expected 404, got %d", resp.StatusCode))
		}
	}

	// DELETE /rpc/items/{id} — the handler writes the declared 204; the
	// client skips the (empty) body and the round-trip succeeds.
	if err := api.DeleteItem(ctx, 7); err != nil {
		errs = append(errs, fmt.Errorf("DeleteItem(): %w", err))
	}
	if _, err := api.GetItem(ctx, GetItemRequest{Id: 7}); err == nil {
		errs = append(errs, fmt.Errorf("GetItem() after DeleteItem(): expected error, got nil"))
	}

	// A raw DELETE reports a declared status: 204 with no body from the Go
	// server's handler-written status, or the TypeScript server's static 200.
	delReq, err := http.NewRequestWithContext(ctx, "DELETE", serverURL+"/rpc/items/10", nil)
	if err != nil {
		errs = append(errs, fmt.Errorf("DELETE /rpc/items/10: %w", err))
	} else {
		delResp, err := http.DefaultClient.Do(delReq)
		if err != nil {
			errs = append(errs, fmt.Errorf("DELETE /rpc/items/10: %w", err))
		} else {
			delBody, _ := io.ReadAll(delResp.Body)
			delResp.Body.Close()
			if delResp.StatusCode == http.StatusNoContent && len(delBody) != 0 {
				errs = append(errs, fmt.Errorf("DELETE /rpc/items/10: expected no body for 204, got %q", delBody))
			} else if delResp.StatusCode != http.StatusOK && delResp.StatusCode != http.StatusNoContent {
				errs = append(errs, fmt.Errorf("DELETE /rpc/items/10: expected 200 or 204, got %d", delResp.StatusCode))
			}
		}
	}

	// Path params overwrite conflicting JSON body fields (decode order:
	// body -> path).
	if _, err := api.CreateItem(ctx, CreateItemRequest{Item: &Item{Id: 9, Name: "nine"}}); err != nil {
		errs = append(errs, fmt.Errorf("CreateItem(9): %w", err))
	}
	overwriteReq, err := http.NewRequestWithContext(ctx, "PUT", serverURL+"/rpc/items/9", strings.NewReader(`{"id": 1, "name": "dave"}`))
	if err != nil {
		errs = append(errs, fmt.Errorf("PUT /rpc/items/9: %w", err))
	} else {
		overwriteReq.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(overwriteReq)
		if err != nil {
			errs = append(errs, fmt.Errorf("PUT /rpc/items/9: %w", err))
		} else {
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errs = append(errs, fmt.Errorf("PUT /rpc/items/9: expected 200, got %d", resp.StatusCode))
			}
			if got, err := api.GetItem(ctx, GetItemRequest{Id: 9}); err != nil || got.Item.Name != "dave" {
				errs = append(errs, fmt.Errorf("GetItem(9) after body/path conflict: %+v, %v", got, err))
			}
			if _, err := api.GetItem(ctx, GetItemRequest{Id: 1}); err == nil {
				errs = append(errs, fmt.Errorf("GetItem(1): expected error, the path param must win over the body id"))
			}
		}
	}

	// Wrong verb on an existing path: webrpc error envelope with Allow header.
	resp, err = http.Post(serverURL+"/rpc/items/7", "application/json", strings.NewReader("{}"))
	if err != nil {
		errs = append(errs, fmt.Errorf("POST /rpc/items/7: %w", err))
	} else {
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			errs = append(errs, fmt.Errorf("POST /rpc/items/7: expected an error status, got 200"))
		}
		if allow := resp.Header.Get("Allow"); allow == "" {
			errs = append(errs, fmt.Errorf("POST /rpc/items/7: expected Allow header"))
		}
	}

	// Path param that fails type coercion: HTTP 400 in the error envelope,
	// with a user-facing message naming the param and its expected type.
	resp, err = http.Get(serverURL + "/rpc/items/not-a-number")
	if err != nil {
		errs = append(errs, fmt.Errorf("GET /rpc/items/not-a-number: %w", err))
	} else {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			errs = append(errs, fmt.Errorf("GET /rpc/items/not-a-number: expected 400, got %d", resp.StatusCode))
		}
		wantCause := `invalid path param 'id': \"not-a-number\" is not a valid uint64`
		if !strings.Contains(string(body), wantCause) {
			errs = append(errs, fmt.Errorf("GET /rpc/items/not-a-number: error cause %q not found in %s", wantCause, body))
		}
	}

	// A body route with body fields rejects non-JSON requests, so cross-site
	// form posts (sent without a CORS preflight) can't reach handlers. A route
	// with zero body fields drops the check, so its body is parsed as JSON and
	// unknown fields are ignored.
	for _, path := range []string{"/rpc/items", "/rpc/items/reset"} {
		resp, err := http.Post(serverURL+path, "text/plain", strings.NewReader(`{"item":{"id":5,"name":"csrf"}}`))
		if err != nil {
			errs = append(errs, fmt.Errorf("text/plain POST %s: %w", path, err))
			continue
		}
		resp.Body.Close()
		want := http.StatusBadRequest
		if path == "/rpc/items/reset" {
			want = http.StatusOK // zero body fields: JSON is parsed, unknown fields ignored
		}
		if resp.StatusCode != want {
			errs = append(errs, fmt.Errorf("text/plain POST %s: expected %d, got %d", path, want, resp.StatusCode))
		}
	}
	if _, err := api.GetItem(ctx, GetItemRequest{Id: 5}); err == nil {
		errs = append(errs, fmt.Errorf("GetItem(5): the text/plain POST must not have created an item"))
	}

	// A body route without inputs still works from the generated client.
	if err := api.ResetItems(ctx); err != nil {
		errs = append(errs, fmt.Errorf("ResetItems(): %w", err))
	}

	// POST /rpc/items/purge — declared `+ success 204` (static): the client
	// skips the empty body and the round-trip succeeds.
	if err := api.PurgeItems(ctx); err != nil {
		errs = append(errs, fmt.Errorf("PurgeItems(): %w", err))
	}

	// A missing required query param is a 400, not a zero value.
	resp, err = http.Get(serverURL + "/rpc/items?tags=a")
	if err != nil {
		errs = append(errs, fmt.Errorf("GET /rpc/items without limit: %w", err))
	} else {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "missing query param 'limit'") {
			errs = append(errs, fmt.Errorf("GET /rpc/items without limit: expected 400 missing query param, got %d %s", resp.StatusCode, body))
		}
	}

	// An empty required list sends no query keys and decodes as empty.
	emptyList, err := api.ListItems(ctx, ListItemsRequest{Tags: []string{}, Limit: 1})
	if err != nil {
		errs = append(errs, fmt.Errorf("ListItems(empty tags): %w", err))
	} else if len(emptyList.Items) == 0 || emptyList.Items[0].Name != "q=false tags=[] limit=1" {
		errs = append(errs, fmt.Errorf("ListItems(empty tags): unexpected response %+v", emptyList.Items))
	}

	// Unknown path: HTTP 404 in the error envelope.
	resp, err = http.Get(serverURL + "/rpc/nope")
	if err != nil {
		errs = append(errs, fmt.Errorf("GET /rpc/nope: %w", err))
	} else {
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			errs = append(errs, fmt.Errorf("GET /rpc/nope: expected 404, got %d", resp.StatusCode))
		}
	}

	if len(errs) > 0 {
		errStrings := []string{}
		for _, err := range errs {
			errStrings = append(errStrings, err.Error())
		}
		return fmt.Errorf("REST tests failed:\n%v", strings.Join(errStrings, "\n"))
	}

	return nil
}
