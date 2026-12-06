//! The Example service of example.ridl, served by the generated server.
//! tests/example.rs calls it with the generated client.

#[rustfmt::skip]
#[path = "example.gen.rs"]
pub mod example;

use std::collections::BTreeMap;
use std::sync::Mutex;

use example::{
    DownloadAvatarRequest, Example, ExampleServer, GetUserRequest, GetUserResponse, Intent, Kind,
    RequestContext, SearchFilter, ServerOptions, UploadAvatarRequest, UploadAvatarResponse, User,
    Version, WebrpcError, WebrpcFile,
};

/// An uploaded avatar, kept in memory.
struct StoredAvatar {
    name: Option<String>,
    content_type: Option<String>,
    data: bytes::Bytes,
}

/// Implements the Example service trait that webrpc-gen generated.
#[derive(Default)]
pub struct ExampleService {
    // Unbounded in-memory demo store; not for production use.
    avatars: Mutex<BTreeMap<u64, StoredAvatar>>,
}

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
        Err(WebrpcError::WEBRPC_ENDPOINT.with_cause(format!(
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

    // UploadAvatar has one file and no []file, so the server streams it: this
    // runs as soon as the avatar part's headers are in, and the FileBody reads
    // the rest of the request. A body that breaks off or outgrows the limit is
    // an error from bytes() here, so read the file to its end before using it.
    async fn upload_avatar(
        &self,
        _ctx: &RequestContext,
        req: UploadAvatarRequest,
    ) -> Result<UploadAvatarResponse, WebrpcError> {
        let avatar = req.avatar;
        let data = avatar.body.bytes().await.map_err(|err| {
            WebrpcError::WEBRPC_BAD_REQUEST.with_cause(format!("failed to read avatar: {err}"))
        })?;
        let size = data.len() as u64;
        let stored = StoredAvatar {
            name: avatar.name,
            content_type: avatar.content_type,
            data,
        };
        self.avatars.lock().unwrap().insert(req.user_id, stored);
        Ok(UploadAvatarResponse { size })
    }

    // The returned file is the raw response body; its name, content type and
    // size go in the response headers.
    async fn download_avatar(
        &self,
        _ctx: &RequestContext,
        req: DownloadAvatarRequest,
    ) -> Result<WebrpcFile, WebrpcError> {
        let avatars = self.avatars.lock().unwrap();
        let avatar = avatars.get(&req.user_id).ok_or_else(|| {
            WebrpcError::USER_NOT_FOUND.with_cause(format!("no avatar for user {}", req.user_id))
        })?;
        Ok(WebrpcFile {
            name: avatar.name.clone(),
            content_type: avatar.content_type.clone(),
            ..WebrpcFile::from_bytes(avatar.data.clone())
        })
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
    router_with_options(ServerOptions::default().on_error(|ctx, err| {
        eprintln!("{} {}: {err}", ctx.method(), ctx.uri().path());
    }))
}

/// The routes with the given server options, such as a larger
/// `max_body_size` for uploads (32 MiB by default).
pub fn router_with_options(options: ServerOptions) -> axum::Router {
    let server = ExampleServer::new(ExampleService::default()).with_options(options);

    axum::Router::new()
        .route("/", axum::routing::get(|| async { "." }))
        .route_service("/v1/Example/{*method}", server)
}

// Service methods are plain async functions: a unit test calls them directly,
// with a RequestContext built from the parts of a request.
#[cfg(test)]
mod tests {
    use super::*;

    fn ctx() -> RequestContext {
        let (parts, ()) = http::Request::new(()).into_parts();
        RequestContext::from(parts)
    }

    #[tokio::test]
    async fn get_user_v2() {
        let service = ExampleService::default();

        let req = GetUserRequest {
            user_id: 7,
            ..GetUserRequest::default()
        };
        let resp = service.get_user_v2(&ctx(), req).await.unwrap();
        assert_eq!(resp.user.id, 7);

        let req = GetUserRequest {
            user_id: 911,
            ..GetUserRequest::default()
        };
        let err = service.get_user_v2(&ctx(), req).await.unwrap_err();
        assert!(err.is(&WebrpcError::USER_NOT_FOUND));
    }
}
