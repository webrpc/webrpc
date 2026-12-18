import Foundation
import XCTest

@testable import InteropTest

// TestApiRestTests ports the generated-client cases of the webrpc REST routes
// suite (tests/client/rest.go RunRESTTests) to the Swift client, run against
// `webrpc-test -server -rest`. The suite's raw HTTP cases test the server, not
// the client, and are left out. The cases share the server's state, so they
// run in one ordered test.
final class TestApiRestTests: XCTestCase {
    func testRestRoutes() async throws {
        guard let url = ProcessInfo.processInfo.environment["WEBRPC_REST_URL"] else {
            throw XCTSkip("WEBRPC_REST_URL is not set; run ./test.sh")
        }
        let api = TestApiRestClient(baseURL: url)

        // POST /rpc/items: request fields in the JSON body.
        let created = try await api.createItem(CreateItemRequest(item: Item(id: 7, name: "alice")))
        XCTAssertEqual(created.item.name, "alice", "CreateItem")

        // GET /rpc/items/{id}: path param plus optional query param.
        let got = try await api.getItem(GetItemRequest(id: 7, details: true))
        XCTAssertEqual(got.item.name, "alice (details)", "GetItem")

        // GET /rpc/items: repeated query keys, required scalar, absent optional.
        let list = try await api.listItems(ListItemsRequest(tags: ["a", "b"], limit: 5))
        XCTAssertTrue(
            list.items.contains { $0.name == "q=false tags=[a b] limit=5" },
            "ListItems: echo item not found in \(list.items.map(\.name))")

        // PUT /rpc/items/{id}: path param plus JSON body (normal form).
        let updated = try await api.updateItem(.init(id: 7, name: "bob"))
        XCTAssertEqual(updated.item.name, "bob", "UpdateItem")

        // PATCH /rpc/items/{id}: optional body field present, then absent.
        var patched = try await api.patchItem(.init(id: 7, name: "carol"))
        XCTAssertEqual(patched.item.name, "carol", "PatchItem")
        patched = try await api.patchItem(.init(id: 7))
        XCTAssertEqual(patched.item.name, "carol", "PatchItem(nil)")

        // QUERY /rpc/items/search: the experimental QUERY verb.
        let found = try await api.queryItems(.init(q: "carol"))
        XCTAssertEqual(found.items.map(\.name), ["carol"], "QueryItems")

        // GET /rpc/items/echo/params: every scalar query param type round-trips.
        let echo = try await api.echoParams(
            .init(
                str: "hello world/&?=+", num: -42, flag: true, fl: 1.5,
                ts: "2026-09-03T12:30:15Z", status: .notAvailable, tags: ["x y", "z+"]))
        XCTAssertEqual(
            echo.echo,
            "str=hello world/&?=+ num=-42 flag=true fl=1.5 ts=2026-09-03T12:30:15Z status=NOT_AVAILABLE tags=[x y z+] opt=<nil>",
            "EchoParams")
        let echoOpt = try await api.echoParams(
            .init(
                str: "s", num: 0, flag: false, fl: 0, ts: "2026-09-03T12:30:15Z", status: .available,
                tags: [], opt: "set"))
        XCTAssertEqual(
            echoOpt.echo,
            "str=s num=0 flag=false fl=0 ts=2026-09-03T12:30:15Z status=AVAILABLE tags=[] opt=set",
            "EchoParams(opt)")

        // GET /rpc/items/{id}/children/{childId}: multiple path params.
        let child = try await api.getChild(.init(id: 1, childId: 2))
        XCTAssertEqual(child.path, "/items/1/children/2", "GetChild")

        // GET /rpc/items/{id}/status/latest: literal segments after the path param.
        let status = try await api.getItemStatus(.init(id: 7))
        XCTAssertEqual(status.status, "latest status of item 7: carol", "GetItemStatus")

        // A method without a route keeps the default webrpc dispatch.
        let rpc = try await api.rpcMethod(.init(id: 7))
        XCTAssertEqual(rpc.item.name, "carol", "RpcMethod")

        // The client calls the canonical (first) route of a method.
        let lookup = try await api.lookupItem(.init(id: 7))
        XCTAssertEqual(lookup.item.name, "carol", "LookupItem")
        let finds = try await api.findItems(.init(q: "carol"))
        XCTAssertEqual(finds.items.map(\.name), ["carol"], "FindItems")

        // GET /rpc/items/big/{id}?n=...: bigint params past 64 bits, and negative ones.
        let maxU256 = "115792089237316195423570985008687907853269984665640564039457584007913129639935"
        var big = try await api.echoBigInt(.init(id: maxU256, n: "-42"))
        XCTAssertEqual(big.id, maxU256, "EchoBigInt id")
        XCTAssertEqual(big.n, "-42", "EchoBigInt n")
        big = try await api.echoBigInt(.init(id: "-7", n: maxU256))
        XCTAssertEqual(big.id, "-7", "EchoBigInt id")
        XCTAssertEqual(big.n, maxU256, "EchoBigInt n")

        // PUT /rpc/items: declared `+ success 200|201`.
        let upserted = try await api.upsertItem(.init(item: Item(id: 10, name: "zoe")))
        XCTAssertEqual(upserted.item.name, "zoe", "UpsertItem")

        // DELETE /rpc/items/{id}: declared 200|204, the empty body is the zero result.
        try await api.deleteItem(.init(id: 7))
        do {
            _ = try await api.getItem(GetItemRequest(id: 7))
            XCTFail("GetItem() after DeleteItem() did not fail")
        } catch is WebRPCError {
            // The item is gone.
        }

        // A body route without inputs.
        try await api.resetItems()

        // POST /rpc/items/purge: declared `+ success 204`.
        try await api.purgeItems()

        // An empty required list sends no query keys and decodes as empty.
        let empty = try await api.listItems(ListItemsRequest(tags: [], limit: 1))
        XCTAssertEqual(empty.items.first?.name, "q=false tags=[] limit=1", "ListItems(empty tags)")
    }

    // Path params that can't form a path segment fail before the request is sent.
    func testInvalidPathParam() async throws {
        let api = TestApiRestClient(baseURL: "http://127.0.0.1:1")
        for id in ["", ".", ".."] {
            do {
                _ = try await api.echoBigInt(.init(id: id, n: "1"))
                XCTFail("EchoBigInt(id: \(id.debugDescription)) did not fail")
            } catch let error as WebRPCError {
                XCTAssertEqual(error.kind.code, WebRPCErrorKind.webrpcBadRequest.code)
            }
        }
    }
}
