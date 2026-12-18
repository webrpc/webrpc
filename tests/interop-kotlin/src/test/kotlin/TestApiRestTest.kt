package io.webrpc.client

import kotlinx.coroutines.runBlocking
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

// Ports the generated-client cases of the webrpc REST routes suite
// (tests/client/rest.go RunRESTTests) to the Kotlin client, run against
// `webrpc-test -server -rest`. The suite's raw HTTP cases test the server,
// not the client, and are left out.
class TestApiRestTest {
    private val url = System.getenv("WEBRPC_REST_URL") ?: error("WEBRPC_REST_URL is not set, run ./test.sh")
    private val api = TestApiRestClient(url, OkHttpWebRpcTransport())

    private fun update(id: ULong, name: String) =
        TestApiRestApi.UpdateItem.Request(id = id, name = name)

    // The tests share the server's item store, so they run as one ordered scenario.
    @Test
    fun restRoutes() = runBlocking {
        // POST /rpc/items: request fields in the JSON body.
        val created = api.createItem(CreateItemRequest(item = Item(id = 7UL, name = "alice")))
        assertEquals("alice", created.item.name, "CreateItem item.name")

        // GET /rpc/items/{id}: path param plus optional query param.
        val got = api.getItem(GetItemRequest(id = 7UL, details = true))
        assertEquals("alice (details)", got.item.name, "GetItem item.name")

        // GET /rpc/items: repeated query keys, required scalar, absent optional.
        val list = api.listItems(ListItemsRequest(tags = listOf("a", "b"), limit = 5u))
        assertTrue(
            list.items.any { it.name == "q=false tags=[a b] limit=5" },
            "ListItems: echo item not found in ${list.items.map { it.name }}",
        )

        // PUT /rpc/items/{id}: path param plus JSON body.
        assertEquals("bob", api.updateItem(update(7UL, "bob")).item.name, "UpdateItem name")

        // PATCH /rpc/items/{id}: optional body field present, then absent.
        assertEquals("carol", api.patchItem(TestApiRestApi.PatchItem.Request(id = 7UL, name = "carol")).item.name, "PatchItem name")
        assertEquals("carol", api.patchItem(TestApiRestApi.PatchItem.Request(id = 7UL)).item.name, "PatchItem(null) name")

        // QUERY /rpc/items/search: the experimental QUERY verb.
        val found = api.queryItems(TestApiRestApi.QueryItems.Request(q = "carol")).items
        assertEquals(1, found.size, "QueryItems count")
        assertEquals("carol", found[0].name, "QueryItems name")

        // GET /rpc/items/echo/params: every scalar query param type round-trips.
        val echo = api.echoParams(
            TestApiRestApi.EchoParams.Request(
                str = "hello world/&?=",
                num = -42,
                flag = true,
                fl = 1.5,
                ts = "2026-09-03T12:30:15Z",
                status = Status.NOT_AVAILABLE,
                tags = listOf("x y", "z"),
            ),
        ).echo
        assertEquals("str=hello world/&?= num=-42 flag=true fl=1.5 ts=2026-09-03T12:30:15Z status=NOT_AVAILABLE tags=[x y z] opt=<nil>", echo, "EchoParams echo")

        // GET /rpc/items/{id}/children/{childId}: multiple path params.
        assertEquals("/items/1/children/2", api.getChild(TestApiRestApi.GetChild.Request(id = 1UL, childId = 2UL)).path, "GetChild path")

        // GET /rpc/items/{id}/status/latest: literal segments after the path param.
        assertEquals("latest status of item 7: carol", api.getItemStatus(TestApiRestApi.GetItemStatus.Request(id = 7UL)).status, "GetItemStatus status")

        // A method without a route keeps the default webrpc dispatch.
        assertEquals("carol", api.rpcMethod(TestApiRestApi.RpcMethod.Request(id = 7UL)).item.name, "RpcMethod name")

        // The client calls the canonical (first) route of a method.
        assertEquals("carol", api.lookupItem(TestApiRestApi.LookupItem.Request(id = 7UL)).item.name, "LookupItem name")
        val findings = api.findItems(TestApiRestApi.FindItems.Request(q = "carol")).items
        assertEquals(1, findings.size, "FindItems count")
        assertEquals("carol", findings[0].name, "FindItems name")

        // GET /rpc/items/big/{id}?n=...: bigint params past 64 bits, and negative ones.
        val maxU256 = (java.math.BigInteger.ONE.shiftLeft(256) - java.math.BigInteger.ONE).toString()
        var big = api.echoBigInt(TestApiRestApi.EchoBigInt.Request(id = maxU256, n = "-42"))
        assertEquals(maxU256, big.id, "EchoBigInt id")
        assertEquals("-42", big.n, "EchoBigInt n")
        big = api.echoBigInt(TestApiRestApi.EchoBigInt.Request(id = "-7", n = maxU256))
        assertEquals("-7", big.id, "EchoBigInt id")
        assertEquals(maxU256, big.n, "EchoBigInt n")

        // PUT /rpc/items: declared `+ success 200|201`.
        assertEquals("zoe", api.upsertItem(TestApiRestApi.UpsertItem.Request(item = Item(id = 10UL, name = "zoe"))).item.name, "UpsertItem name")

        // DELETE /rpc/items/{id}: declared 204, the empty body is the zero result.
        api.deleteItem(TestApiRestApi.DeleteItem.Request(id = 7UL))
        assertFailsWith<WebRpcError>("GetItem() after DeleteItem()") { api.getItem(GetItemRequest(id = 7UL)) }

        // A body route without inputs.
        api.resetItems()

        // POST /rpc/items/purge: declared `+ success 204`.
        api.purgeItems()

        // An empty required list sends no query keys and decodes as empty.
        val empty = api.listItems(ListItemsRequest(tags = emptyList(), limit = 1u))
        assertTrue(
            empty.items.isNotEmpty() && empty.items[0].name == "q=false tags=[] limit=1",
            "ListItems(empty tags): unexpected items ${empty.items.map { it.name }}",
        )
    }

    // Path params that can't form a path segment fail before the request is sent.
    @Test
    fun invalidPathParam() = runBlocking {
        val offline = TestApiRestClient("http://127.0.0.1:1", OkHttpWebRpcTransport())
        for (id in listOf("", ".", "..")) {
            val error = assertFailsWith<WebRpcError>("EchoBigInt(id: \"$id\") did not fail") {
                offline.echoBigInt(TestApiRestApi.EchoBigInt.Request(id = id, n = "1"))
            }
            assertEquals(ErrorKind.WEBRPC_BAD_REQUEST, error.errorKind, "EchoBigInt(id: \"$id\") kind")
        }
    }
}
