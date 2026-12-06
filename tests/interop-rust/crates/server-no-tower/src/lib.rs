#[rustfmt::skip]
#[path = "wire.gen.rs"]
pub mod wire;

#[cfg(test)]
mod tests {
    use std::future::Future;
    use std::pin::pin;
    use std::task::{Context, Poll, Waker};

    use bytes::Bytes;
    use http::{Method, Request, StatusCode};
    use http_body_util::{BodyExt, Full};

    use crate::wire::{
        EchoRequest, EchoResponse, Node, RequestContext, T, WebrpcError, Wire, WireServer,
        WireTypes,
    };

    struct WireSvc;

    impl Wire for WireSvc {
        async fn get_zero(&self, _ctx: &RequestContext) -> Result<WireTypes, WebrpcError> {
            Ok(WireTypes::default())
        }

        async fn echo(
            &self,
            _ctx: &RequestContext,
            wire: WireTypes,
        ) -> Result<WireTypes, WebrpcError> {
            Ok(wire)
        }

        async fn echo_succinct(
            &self,
            _ctx: &RequestContext,
            req: EchoRequest,
        ) -> Result<EchoResponse, WebrpcError> {
            Ok(EchoResponse { wire: req.wire })
        }

        async fn fail(&self, _ctx: &RequestContext, _code: i64) -> Result<(), WebrpcError> {
            Err(WebrpcError::WIRE_NOT_FOUND)
        }

        async fn new_(
            &self,
            _ctx: &RequestContext,
            t: T,
            node: Node,
        ) -> Result<(T, Node), WebrpcError> {
            Ok((t, node))
        }
    }

    fn block_on<F: Future>(fut: F) -> F::Output {
        let mut fut = pin!(fut);
        let mut cx = Context::from_waker(Waker::noop());
        match fut.as_mut().poll(&mut cx) {
            Poll::Ready(out) => out,
            Poll::Pending => panic!("unexpected Pending in synchronous handle test"),
        }
    }

    #[test]
    fn handle_works_without_tower_service() {
        let server = WireServer::new(WireSvc);
        let req = Request::builder()
            .method(Method::POST)
            .uri("/rpc/Wire/GetZero")
            .header("content-type", "application/json")
            .body(Full::new(Bytes::from_static(b"{}")))
            .unwrap();
        let resp = block_on(server.handle(req));
        assert_eq!(resp.status(), StatusCode::OK);
        let body = block_on(resp.into_body().collect()).unwrap().to_bytes();
        let val: serde_json::Value = serde_json::from_slice(&body).unwrap();
        assert!(val.get("wire").is_some(), "unexpected response: {val}");
    }
}
