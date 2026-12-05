//! The Example service of example.ridl, served by the generated server.
//! tests/example.rs calls it with the generated client.

#[rustfmt::skip]
#[path = "example.gen.rs"]
pub mod example;

use std::collections::BTreeMap;
use std::sync::Arc;

use example::{
    Example, ExampleServer, GetUserRequest, GetUserResponse, Intent, Kind, RequestContext,
    SearchFilter, ServerOptions, User, Version, WebrpcError,
};

/// Implements the Example service trait that webrpc-gen generated.
pub struct ExampleService;

impl Example for ExampleService {
    async fn ping(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
        Ok(())
    }

    async fn status(&self, _ctx: &RequestContext) -> Result<bool, WebrpcError> {
        Ok(true)
    }

    async fn version(&self, _ctx: &RequestContext) -> Result<Version, WebrpcError> {
        Ok(Version {
            webrpc_version: example::WEBRPC_VERSION.to_owned(),
            schema_version: example::WEBRPC_SCHEMA_VERSION.to_owned(),
            schema_hash: example::WEBRPC_SCHEMA_HASH.to_owned(),
        })
    }

    // GetUser is deprecated in the schema. The Go example refuses it in an
    // OnRequest hook; here the method itself does.
    async fn get_user(
        &self,
        ctx: &RequestContext,
        _req: GetUserRequest,
    ) -> Result<GetUserResponse, WebrpcError> {
        Err(WebrpcError::WEBRPC_BAD_REQUEST.with_cause(format!(
            "endpoint {} has been deprecated in favor of GetUserV2",
            ctx.uri().path()
        )))
    }

    async fn get_user_v2(
        &self,
        _ctx: &RequestContext,
        req: GetUserRequest,
    ) -> Result<GetUserResponse, WebrpcError> {
        match req.user_id {
            911 => Err(WebrpcError::USER_NOT_FOUND),
            31337 => {
                Err(WebrpcError::USER_NOT_FOUND
                    .with_cause(format!("unknown user id {}", req.user_id)))
            }
            id => Ok(GetUserResponse {
                code: 200,
                user: User {
                    id,
                    username: "hihi".to_owned(),
                    kind: Kind::Admin,
                    intent: Intent::OpenSession,
                    ..User::default()
                },
                profile: "https://www.google.com/images/john-doe.jpg".to_owned(),
            }),
        }
    }

    async fn find_user(
        &self,
        _ctx: &RequestContext,
        s: SearchFilter,
    ) -> Result<(String, User), WebrpcError> {
        let user = User {
            id: 123,
            username: s.q.clone(),
            ..User::default()
        };
        Ok((s.q, user))
    }

    async fn get_intents(&self, _ctx: &RequestContext) -> Result<Vec<Intent>, WebrpcError> {
        Ok(vec![
            Intent::OpenSession,
            Intent::CloseSession,
            Intent::ValidateSession,
        ])
    }

    async fn count_intents(
        &self,
        _ctx: &RequestContext,
        _user_id: u64,
    ) -> Result<BTreeMap<Intent, u32>, WebrpcError> {
        Ok(BTreeMap::from([
            (Intent::OpenSession, 1),
            (Intent::CloseSession, 2),
            (Intent::ValidateSession, 3),
        ]))
    }
}

/// The HTTP routes of the example: the generated server is one tower
/// `Service`, mounted under its path prefix.
pub fn router() -> axum::Router {
    let options = ServerOptions {
        on_error: Some(Arc::new(|ctx: &RequestContext, err: &WebrpcError| {
            eprintln!("{} {}: {err}", ctx.method(), ctx.uri().path());
        })),
        ..ServerOptions::default()
    };
    let server = ExampleServer::new(ExampleService).with_options(options);

    axum::Router::new()
        .route("/", axum::routing::get(|| async { "." }))
        .route_service("/v1/Example/{*method}", server)
}
