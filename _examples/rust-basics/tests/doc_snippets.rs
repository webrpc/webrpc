//! The Rust snippets of gen/rust/README.md and skills/webrpc/SKILL.md, copied
//! here as written, so that a change to the generated code that breaks one
//! fails this build. Snippets marked "sketch" in the docs are left out, except
//! the trait methods they show. The client snippets are compiled, not run.

#![allow(dead_code)]

// Not formatted, so that the snippets stay as the docs show them.
#[rustfmt::skip]
mod snippets {
    use rust_basics::example;

    use example::{
        DownloadAvatarRequest, SearchFilter, Intent, ServerOptions, UploadAvatarRequest,
        UploadAvatarResponse, Version, WebrpcFile,
    };

    // README "Serving", SKILL "Rust server and client".
    use example::{Example, ExampleServer, GetUserRequest, GetUserResponse, RequestContext, User, WebrpcError};

    struct MyService;

    impl Example for MyService {
        async fn ping(&self, _ctx: &RequestContext) -> Result<(), WebrpcError> {
            Ok(())
        }

        async fn get_user_v2(&self, _ctx: &RequestContext, req: GetUserRequest) -> Result<GetUserResponse, WebrpcError> {
            if req.user_id == 911 {
                return Err(WebrpcError::USER_NOT_FOUND.with_cause(format!("no user {}", req.user_id)));
            }
            let user = User { id: req.user_id, ..Default::default() };
            Ok(GetUserResponse { user, ..Default::default() })
        }

        // README "File uploads and downloads".
        // Read an upload to its end before using it.
        async fn upload_avatar(&self, _ctx: &RequestContext, req: UploadAvatarRequest) -> Result<UploadAvatarResponse, WebrpcError> {
            let data = req.avatar.body.bytes().await.map_err(|err| WebrpcError::WEBRPC_BAD_REQUEST.with_cause(err))?;
            Ok(UploadAvatarResponse { size: data.len() as u64 })
        }

        async fn download_avatar(&self, _ctx: &RequestContext, req: DownloadAvatarRequest) -> Result<WebrpcFile, WebrpcError> {
            let data = std::fs::read(format!("avatars/{}.png", req.user_id))
                .map_err(|err| WebrpcError::USER_NOT_FOUND.with_cause(err))?;
            Ok(WebrpcFile::from_bytes(data).with_content_type("image/png"))
        }


        // The rest of the trait, which the snippets leave out.
        async fn status(&self, _ctx: &RequestContext) -> Result<bool, WebrpcError> {
            Ok(true)
        }

        async fn version(&self, _ctx: &RequestContext) -> Result<Version, WebrpcError> {
            Ok(Version::default())
        }

        async fn get_user(&self, ctx: &RequestContext, req: GetUserRequest) -> Result<GetUserResponse, WebrpcError> {
            self.get_user_v2(ctx, req).await
        }

        async fn find_user(&self, _ctx: &RequestContext, s: SearchFilter) -> Result<(String, User), WebrpcError> {
            Ok((s.q, User::default()))
        }

        async fn get_intents(&self, _ctx: &RequestContext) -> Result<Vec<Intent>, WebrpcError> {
            Ok(Vec::new())
        }

        async fn count_intents(&self, _ctx: &RequestContext, _user_id: u64) -> Result<std::collections::BTreeMap<Intent, u32>, WebrpcError> {
            Ok(Default::default())
        }
    }

    // README "Unit tests", SKILL "Unit-test a method without a server".
    #[tokio::test]
    async fn unknown_user() {
        let req = GetUserRequest { user_id: 911, ..Default::default() };
        let err = MyService.get_user_v2(&RequestContext::default(), req).await.unwrap_err();
        assert!(err.is(&WebrpcError::USER_NOT_FOUND));
    }

    // README "Calling", SKILL "Client".
    async fn calling() -> Result<(), Box<dyn std::error::Error>> {
        let client = example::ExampleClient::new("http://localhost:4242", reqwest::Client::new());
        let req = example::GetUserRequest { user_id: 1, ..Default::default() };
        match client.get_user_v2(&req).await {
            Ok(resp) => println!("{}", resp.user.username),
            Err(err) if err.is(&example::WebrpcError::USER_NOT_FOUND) => println!("no such user"),
            Err(err) => return Err(err.into()),
        }
        Ok(())
    }

    // README "Calling": a custom transport.
    use example::{BoxError, RequestBody, Transport};

    struct WithToken {
        http: reqwest::Client,
        token: String,
    }

    impl Transport for WithToken {
        type ResponseBody = reqwest::Body;

        async fn send(&self, mut request: http::Request<RequestBody>) -> Result<http::Response<reqwest::Body>, BoxError> {
            let value = format!("Bearer {}", self.token).parse()?;
            request.headers_mut().insert(http::header::AUTHORIZATION, value);
            self.http.send(request).await
        }
    }

    // README "axum", SKILL "Serve it with axum".
    async fn serve_axum() -> std::io::Result<()> {
        let server = ExampleServer::new(MyService);
        let app = axum::Router::new().route_service("/v1/Example/{*method}", server);
        let listener = tokio::net::TcpListener::bind("127.0.0.1:4242").await?;
        axum::serve(listener, app).await
    }

    // README "axum": fallback mounting for services with REST routes.
    fn serve_axum_fallback() {
        let server = ExampleServer::new(MyService);
        let app = axum::Router::new().fallback_service(server);
        let _: axum::Router = app;
    }

    // README "Request size and middleware", SKILL "Options".
    fn options() -> axum::Router {
        let options = ServerOptions::default()
            .max_body_size(64 << 20)
            .on_error(|ctx, err| eprintln!("{} {}: {err}", ctx.method(), ctx.uri().path()));
        let server = ExampleServer::new(MyService).with_options(options);
        axum::Router::new().route_service("/v1/Example/{*method}", server)
    }

    // README "File uploads and downloads": the client.
    async fn files(client: example::ExampleClient<reqwest::Client>) -> Result<(), example::BoxError> {
        // An argument holding a file is passed by value.
        let png = std::fs::read("me.png")?;
        let avatar = WebrpcFile::from_bytes(png).with_name("me.png").with_content_type("image/png");
        client.upload_avatar(UploadAvatarRequest { user_id: 7, avatar }).await?;
        let file = client.download_avatar(&DownloadAvatarRequest { user_id: 7 }).await?;
        let data = file.body.bytes().await?;
        println!("{} bytes of {:?}", data.len(), file.content_type);
        Ok(())
    }
}
