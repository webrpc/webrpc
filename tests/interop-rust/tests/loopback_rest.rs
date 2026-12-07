use std::collections::BTreeMap;
use std::error::Error as StdError;
use std::future::Future;
use std::sync::{Arc, Mutex};

use bytes::Bytes;
use chrono::{DateTime, SecondsFormat, Utc};
use http::{Method, Request, StatusCode, header};
use http_body_util::{BodyExt, Full};

#[rustfmt::skip]
#[path = "../src/combined.gen.rs"]
mod combined;

use combined::{
    BigInt, BoxError, CreateItemRequest, CreateItemResponse, GetItemRequest, GetItemResponse, Item,
    ListItemsRequest, ListItemsResponse, RequestBody, RequestContext, ResponseBody, Status,
    TestApiRest, TestApiRestClient, TestApiRestServer, Transport, WebrpcError,
};

fn assert_send_sync_unpin<T: Send + Sync + Unpin>() {}

#[derive(Default)]
struct TestRestService {
    items: Mutex<BTreeMap<u64, Item>>,
}

fn no_item(id: u64) -> WebrpcError {
    WebrpcError::UNEXPECTED_VALUE.with_cause(format!("no item {id}"))
}

impl TestRestService {
    fn items(&self) -> std::sync::MutexGuard<'_, BTreeMap<u64, Item>> {
        self.items.lock().unwrap_or_else(|err| err.into_inner())
    }

    fn query(&self, q: &str) -> Vec<Item> {
        self.items()
            .values()
            .filter(|item| item.name.contains(q))
            .cloned()
            .collect()
    }

    fn lookup(&self, id: u64) -> Result<Item, WebrpcError> {
        self.items().get(&id).cloned().ok_or_else(|| no_item(id))
    }
}

impl TestApiRest for TestRestService {
    async fn get_item(
        &self,
        _ctx: &RequestContext,
        req: GetItemRequest,
    ) -> Result<GetItemResponse, WebrpcError> {
        let mut item = self.lookup(req.id)?;
        if req.details == Some(true) {
            item.name += " (details)";
        }
        Ok(GetItemResponse { item })
    }

    async fn list_items(
        &self,
        _ctx: &RequestContext,
        req: ListItemsRequest,
    ) -> Result<ListItemsResponse, WebrpcError> {
        let echo = format!(
            "q={} tags=[{}] limit={}",
            req.q.is_some(),
            req.tags.join(" "),
            req.limit
        );
        let mut items = vec![Item { id: 0, name: echo }];
        items.extend(self.items().values().cloned());
        Ok(ListItemsResponse { items })
    }

    async fn create_item(
        &self,
        _ctx: &RequestContext,
        req: CreateItemRequest,
    ) -> Result<CreateItemResponse, WebrpcError> {
        self.items().insert(req.item.id, req.item.clone());
        Ok(CreateItemResponse { item: req.item })
    }

    async fn update_item(
        &self,
        _ctx: &RequestContext,
        id: u64,
        name: String,
    ) -> Result<Item, WebrpcError> {
        let mut items = self.items();
        let item = items.get_mut(&id).ok_or_else(|| no_item(id))?;
        item.name = name;
        Ok(item.clone())
    }

    async fn patch_item(
        &self,
        _ctx: &RequestContext,
        id: u64,
        name: Option<String>,
    ) -> Result<Item, WebrpcError> {
        let mut items = self.items();
        let item = items.get_mut(&id).ok_or_else(|| no_item(id))?;
        if let Some(name) = name {
            item.name = name;
        }
        Ok(item.clone())
    }

    async fn upsert_item(&self, ctx: &RequestContext, item: Item) -> Result<Item, WebrpcError> {
        // Declared 200|201: 201 on create, default 200 on update.
        if self.items().insert(item.id, item.clone()).is_none() {
            ctx.set_status(StatusCode::CREATED);
        }
        Ok(item)
    }

    async fn delete_item(&self, ctx: &RequestContext, id: u64) -> Result<(), WebrpcError> {
        self.items().remove(&id).ok_or_else(|| no_item(id))?;
        // Declared 200|204 with an empty response: ID 10 picks 200, others 204.
        ctx.set_status(if id == 10 {
            StatusCode::OK
        } else {
            StatusCode::NO_CONTENT
        });
        Ok(())
    }

    async fn purge_items(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
        self.items().clear();
        Ok(())
    }

    async fn query_items(
        &self,
        _ctx: &RequestContext,
        q: String,
    ) -> Result<Vec<Item>, WebrpcError> {
        Ok(self.query(&q))
    }

    async fn echo_params(
        &self,
        _ctx: &RequestContext,
        str: String,
        num: i64,
        flag: bool,
        fl: f64,
        ts: DateTime<Utc>,
        status: Status,
        tags: Vec<String>,
        opt: Option<String>,
    ) -> Result<String, WebrpcError> {
        let status = serde_json::to_value(status)
            .map_err(|err| WebrpcError::WEBRPC_BAD_RESPONSE.with_cause(format!("status: {err}")))?;
        Ok(format!(
            "str={str} num={num} flag={flag} fl={fl} ts={} status={} tags=[{}] opt={}",
            ts.to_rfc3339_opts(SecondsFormat::Secs, true),
            status.as_str().unwrap_or_default(),
            tags.join(" "),
            opt.as_deref().unwrap_or("<nil>"),
        ))
    }

    async fn get_child(
        &self,
        _ctx: &RequestContext,
        id: u64,
        child_id: u64,
    ) -> Result<String, WebrpcError> {
        Ok(format!("/items/{id}/children/{child_id}"))
    }

    async fn get_item_status(&self, _ctx: &RequestContext, id: u64) -> Result<String, WebrpcError> {
        let item = self.lookup(id)?;
        Ok(format!("latest status of item {id}: {}", item.name))
    }

    async fn reset_items(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
        self.items().clear();
        Ok(())
    }

    async fn lookup_item(&self, _ctx: &RequestContext, id: u64) -> Result<Item, WebrpcError> {
        self.lookup(id)
    }

    async fn find_items(&self, _ctx: &RequestContext, q: String) -> Result<Vec<Item>, WebrpcError> {
        Ok(self.query(&q))
    }

    async fn echo_big_int(
        &self,
        _ctx: &RequestContext,
        id: BigInt,
        n: BigInt,
    ) -> Result<(BigInt, BigInt), WebrpcError> {
        Ok((id, n))
    }

    async fn rpc_method(&self, _ctx: &RequestContext, id: u64) -> Result<Item, WebrpcError> {
        self.lookup(id)
    }
}

#[derive(Clone)]
struct RestLoopbackTransport {
    server: TestApiRestServer<TestRestService>,
    last_status: Arc<Mutex<Option<StatusCode>>>,
}

impl RestLoopbackTransport {
    fn new() -> Self {
        Self {
            server: TestApiRestServer::new(TestRestService::default()),
            last_status: Arc::new(Mutex::new(None)),
        }
    }

    fn take_status(&self) -> StatusCode {
        self.last_status
            .lock()
            .unwrap()
            .take()
            .expect("no response status recorded")
    }
}

impl Transport for RestLoopbackTransport {
    type ResponseBody = ResponseBody;

    fn send(
        &self,
        request: http::Request<RequestBody>,
    ) -> impl Future<Output = Result<http::Response<Self::ResponseBody>, BoxError>> + Send {
        let server = self.server.clone();
        let last_status = Arc::clone(&self.last_status);
        async move {
            let response = server.handle(request).await;
            *last_status.lock().unwrap() = Some(response.status());
            Ok(response)
        }
    }
}

#[tokio::test]
async fn rust_rest_client_against_rust_rest_server_loopback() {
    assert_send_sync_unpin::<RequestBody>();
    assert_send_sync_unpin::<ResponseBody>();
    assert_send_sync_unpin::<TestApiRestClient<RestLoopbackTransport>>();

    let transport = RestLoopbackTransport::new();
    let client = TestApiRestClient::new("http://loopback.test", transport.clone());

    // 1. POST /rpc/items -> 201 Created
    let created = client
        .create_item(&CreateItemRequest {
            item: Item {
                id: 7,
                name: "alice".into(),
            },
        })
        .await
        .expect("CreateItem");
    assert_eq!(transport.take_status(), StatusCode::CREATED);
    assert_eq!(created.item.id, 7);
    assert_eq!(created.item.name, "alice");

    // 2. GET /rpc/items/{id}?details=true -> 200 OK
    let got = client
        .get_item(&GetItemRequest {
            id: 7,
            details: Some(true),
        })
        .await
        .expect("GetItem(details=true)");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(got.item.name, "alice (details)");

    // 3. GET /rpc/items?tags=a&tags=b&limit=5 (q omitted) -> 200 OK
    let list = client
        .list_items(&ListItemsRequest {
            q: None,
            tags: vec!["a".into(), "b".into()],
            limit: 5,
        })
        .await
        .expect("ListItems");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert!(
        list.items
            .iter()
            .any(|i| i.name == "q=false tags=[a b] limit=5"),
        "missing echo item in {:?}",
        list.items
    );

    // 4. PUT /rpc/items/{id} -> 200 OK
    let updated = client.update_item(7, "bob").await.expect("UpdateItem");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(updated.name, "bob");

    // 5. PATCH /rpc/items/{id} with Some and None -> 200 OK
    let patched = client
        .patch_item(7, Some("carol"))
        .await
        .expect("PatchItem(Some)");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(patched.name, "carol");

    let patched = client.patch_item(7, None).await.expect("PatchItem(None)");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(patched.name, "carol");

    // 6. QUERY /rpc/items/search -> 200 OK
    let found = client.query_items("carol").await.expect("QueryItems");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(found.len(), 1);
    assert_eq!(found[0].name, "carol");

    // 7. GET /rpc/items/echo/params -> 200 OK (escaping, enum, timestamp, repeated tags, None opt)
    let ts: DateTime<Utc> = "2026-09-03T12:30:15Z".parse().unwrap();
    let echo = client
        .echo_params(
            "hello world/&?=",
            -42,
            true,
            1.5,
            ts,
            Status::NotAvailable,
            &["x y".to_owned(), "z".to_owned()],
            None,
        )
        .await
        .expect("EchoParams(None)");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(
        echo,
        "str=hello world/&?= num=-42 flag=true fl=1.5 ts=2026-09-03T12:30:15Z status=NOT_AVAILABLE tags=[x y z] opt=<nil>"
    );

    let echo_opt = client
        .echo_params(
            "plain",
            1,
            false,
            0.25,
            ts,
            Status::Available,
            &[],
            Some("yes"),
        )
        .await
        .expect("EchoParams(Some)");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(
        echo_opt,
        "str=plain num=1 flag=false fl=0.25 ts=2026-09-03T12:30:15Z status=AVAILABLE tags=[] opt=yes"
    );

    // 8. GET /rpc/items/{id}/children/{childId}
    let child = client.get_child(1, 2).await.expect("GetChild");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(child, "/items/1/children/2");

    // 9. GET /rpc/items/{id}/status/latest
    let status = client.get_item_status(7).await.expect("GetItemStatus");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(status, "latest status of item 7: carol");

    // 10. Non-routed RPC method on REST service
    let item = client.rpc_method(7).await.expect("RpcMethod");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(item.name, "carol");

    // 11. Canonical GET /rpc/items/lookup/{id}
    let looked = client.lookup_item(7).await.expect("LookupItem");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(looked.name, "carol");

    // 11b. LookupItem alias: legacy RPC-shaped POST /rpc/TestApiRest/LookupItem
    let raw_lookup_req = Request::builder()
        .method(Method::POST)
        .uri("/rpc/TestApiRest/LookupItem")
        .header(header::CONTENT_TYPE, "application/json")
        .body(Full::new(Bytes::from_static(br#"{"id": 7}"#)))
        .unwrap();
    let raw_lookup_resp = transport.server.handle(raw_lookup_req).await;
    assert_eq!(raw_lookup_resp.status(), StatusCode::OK);
    let raw_lookup_bytes = raw_lookup_resp
        .into_body()
        .collect()
        .await
        .expect("raw lookup body")
        .to_bytes();
    let raw_lookup_json: serde_json::Value =
        serde_json::from_slice(&raw_lookup_bytes).expect("raw lookup json");
    assert_eq!(raw_lookup_json["item"]["id"], 7);
    assert_eq!(raw_lookup_json["item"]["name"], "carol");

    // 12. Canonical GET /rpc/items/find?q=...
    let found = client.find_items("carol").await.expect("FindItems");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(found.len(), 1);
    assert_eq!(found[0].name, "carol");

    // 12b. FindItems alias: QUERY /rpc/items/find reading JSON body
    let raw_query_req = Request::builder()
        .method(Method::from_bytes(b"QUERY").unwrap())
        .uri("/rpc/items/find")
        .header(header::CONTENT_TYPE, "application/json")
        .body(Full::new(Bytes::from_static(br#"{"q": "carol"}"#)))
        .unwrap();
    let raw_query_resp = transport.server.handle(raw_query_req).await;
    assert_eq!(raw_query_resp.status(), StatusCode::OK);
    let raw_query_bytes = raw_query_resp
        .into_body()
        .collect()
        .await
        .expect("raw query body")
        .to_bytes();
    let raw_query_json: serde_json::Value =
        serde_json::from_slice(&raw_query_bytes).expect("raw query json");
    let raw_items = raw_query_json["items"].as_array().expect("items array");
    assert_eq!(raw_items.len(), 1);
    assert_eq!(raw_items[0]["id"], 7);
    assert_eq!(raw_items[0]["name"], "carol");

    // 12c. bigint path and query params past 64 bits, and negative ones;
    // anything but an optional '-' and decimal digits is a 400.
    let max_u256: BigInt =
        "115792089237316195423570985008687907853269984665640564039457584007913129639935"
            .parse()
            .expect("bigint");
    let neg = BigInt::from(-42i64);
    let echoed = client
        .echo_big_int(&max_u256, &neg)
        .await
        .expect("EchoBigInt");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(echoed, (max_u256.clone(), neg.clone()));
    let echoed = client
        .echo_big_int(&neg, &max_u256)
        .await
        .expect("EchoBigInt");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(echoed, (neg, max_u256));
    for uri in [
        "/rpc/items/big/%2B5?n=1",
        "/rpc/items/big/1?n=0x1f",
        "/rpc/items/big/1?n=1_000",
    ] {
        let req = Request::builder()
            .uri(uri)
            .body(Full::new(Bytes::new()))
            .unwrap();
        assert_eq!(
            transport.server.handle(req).await.status(),
            StatusCode::BAD_REQUEST,
            "{uri}"
        );
    }

    // 13. PUT /rpc/items (200|201): 201 on create, 200 on update
    let upserted = client
        .upsert_item(&Item {
            id: 10,
            name: "zoe".into(),
        })
        .await
        .expect("UpsertItem create");
    assert_eq!(transport.take_status(), StatusCode::CREATED);
    assert_eq!(upserted.name, "zoe");

    let upserted = client
        .upsert_item(&Item {
            id: 10,
            name: "zoe-2".into(),
        })
        .await
        .expect("UpsertItem update");
    assert_eq!(transport.take_status(), StatusCode::OK);
    assert_eq!(upserted.name, "zoe-2");

    // 14. DELETE /rpc/items/{id} (200|204): 204 for id 7, 200 (bodyless) for id 10
    client.delete_item(7).await.expect("DeleteItem(7)");
    assert_eq!(transport.take_status(), StatusCode::NO_CONTENT);

    client.delete_item(10).await.expect("DeleteItem(10)");
    assert_eq!(transport.take_status(), StatusCode::OK);

    // Missing item returns UNEXPECTED_VALUE with restored cause/source.
    let err = client
        .get_item(&GetItemRequest {
            id: 7,
            details: None,
        })
        .await
        .expect_err("GetItem(7) after DeleteItem must fail");
    assert_eq!(err.code, WebrpcError::UNEXPECTED_VALUE.code);
    assert_eq!(err.cause.as_deref(), Some("no item 7"));
    assert_eq!(
        err.source().map(ToString::to_string).as_deref(),
        Some("no item 7")
    );

    // 15. POST /rpc/items/reset (200, empty outputs)
    client.reset_items().await.expect("ResetItems");
    assert_eq!(transport.take_status(), StatusCode::OK);

    // 16. POST /rpc/items/purge (204, empty outputs)
    client.purge_items().await.expect("PurgeItems");
    assert_eq!(transport.take_status(), StatusCode::NO_CONTENT);
}
