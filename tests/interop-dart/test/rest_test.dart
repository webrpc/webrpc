import 'dart:io';

import 'package:interop_dart/rest.gen.dart';
import 'package:test/test.dart';

// Ports the generated-client cases of the webrpc REST routes suite
// (tests/client/rest.go RunRESTTests) to the Dart client, run against
// `webrpc-test -server -rest`. The suite's raw HTTP cases test the server,
// not the client, and are left out.
void main() {
  final Uri url = Uri.parse(Platform.environment['WEBRPC_REST_URL'] ?? 'http://127.0.0.1:9976');
  final TestApiRest api = TestApiRestImpl(url.toString());

  setUpAll(() async {
    // The server is started right before the tests: wait until it listens.
    for (int tries = 0;; tries++) {
      try {
        (await Socket.connect(url.host, url.port)).destroy();
        return;
      } on SocketException {
        if (tries >= 300) rethrow;
        await Future<void>.delayed(const Duration(milliseconds: 100));
      }
    }
  });

  // The cases share the server's item store and run in order.
  // POST /rpc/items: request fields in the JSON body.
  test('CreateItem', () async {
    final created = await api.createItem(CreateItemRequest(item: Item(id: 7, name: 'alice')));
    expect(created.createItemResponse.item.name, 'alice');
  });

  // GET /rpc/items/{id}: path param plus optional query param.
  test('GetItem', () async {
    final got = await api.getItem(GetItemRequest(id: 7, details: true));
    expect(got.getItemResponse.item.name, 'alice (details)');
  });

  // GET /rpc/items: repeated query keys, required scalar, absent optional.
  test('ListItems', () async {
    final list = await api.listItems(ListItemsRequest(q: null, tags: ['a', 'b'], limit: 5));
    final names = list.listItemsResponse.items.map((Item i) => i.name).toList();
    expect(names, contains('q=false tags=[a b] limit=5'));
  });

  // PUT /rpc/items/{id}: path param plus JSON body (normal form).
  test('UpdateItem', () async {
    final updated = await api.updateItem(7, 'bob');
    expect(updated.item.name, 'bob');
  });

  // PATCH /rpc/items/{id}: optional body field present, then absent.
  test('PatchItem', () async {
    expect((await api.patchItem(7, 'carol')).item.name, 'carol');
  });
  test('PatchItem(null)', () async {
    expect((await api.patchItem(7, null)).item.name, 'carol');
  });

  // QUERY /rpc/items/search: the experimental QUERY verb.
  test('QueryItems', () async {
    final found = await api.queryItems('carol');
    expect(found.items, hasLength(1));
    expect(found.items[0].name, 'carol');
  });

  // GET /rpc/items/echo/params: every scalar query param type round-trips.
  test('EchoParams', () async {
    final ts = DateTime.utc(2026, 9, 3, 12, 30, 15);
    final echo = await api.echoParams('hello world/&?=', -42, true, 1.5, ts, Status.NOT_AVAILABLE, ['x y', 'z'], null);
    expect(echo.echo, 'str=hello world/&?= num=-42 flag=true fl=1.5 ts=2026-09-03T12:30:15Z status=NOT_AVAILABLE tags=[x y z] opt=<nil>');
  });

  // GET /rpc/items/{id}/children/{childId}: multiple path params.
  test('GetChild', () async {
    expect((await api.getChild(1, 2)).path, '/items/1/children/2');
  });

  // GET /rpc/items/{id}/status/latest: literal segments after the path param.
  test('GetItemStatus', () async {
    expect((await api.getItemStatus(7)).status, 'latest status of item 7: carol');
  });

  // A method without a route keeps the default webrpc dispatch.
  test('RpcMethod', () async {
    expect((await api.rpcMethod(7)).item.name, 'carol');
  });

  // The client calls the canonical (first) route of a method.
  test('LookupItem', () async {
    expect((await api.lookupItem(7)).item.name, 'carol');
  });
  test('FindItems', () async {
    final found = await api.findItems('carol');
    expect(found.items, hasLength(1));
    expect(found.items[0].name, 'carol');
  });

  // GET /rpc/items/big/{id}?n=...: bigint params past 64 bits, and negative ones.
  test('EchoBigInt', () async {
    final BigInt maxU256 = (BigInt.one << 256) - BigInt.one;
    var echoed = await api.echoBigInt(maxU256, BigInt.from(-42));
    expect(echoed.id, maxU256);
    expect(echoed.n, BigInt.from(-42));
    echoed = await api.echoBigInt(BigInt.from(-7), maxU256);
    expect(echoed.id, BigInt.from(-7));
    expect(echoed.n, maxU256);
  });

  // PUT /rpc/items: declared `+ success 200|201`.
  test('UpsertItem', () async {
    expect((await api.upsertItem(Item(id: 10, name: 'zoe'))).item.name, 'zoe');
  });

  // DELETE /rpc/items/{id}: declared 204, the empty body is the zero result.
  test('DeleteItem', () async {
    await api.deleteItem(7);
    await expectLater(api.getItem(GetItemRequest(id: 7, details: null)), throwsA(anyOf(isA<WebrpcError>(), isA<WebrpcException>())));
  });

  // A body route without inputs.
  test('ResetItems', () async {
    await api.resetItems();
  });

  // POST /rpc/items/purge: declared `+ success 204`.
  test('PurgeItems', () async {
    await api.purgeItems();
  });

  // An empty required list sends no query keys and decodes as empty.
  test('ListItems(empty tags)', () async {
    final list = await api.listItems(ListItemsRequest(q: null, tags: [], limit: 1));
    final names = list.listItemsResponse.items.map((Item i) => i.name).toList();
    expect(names.isNotEmpty && names[0] == 'q=false tags=[] limit=1', isTrue, reason: '$names');
  });
}
