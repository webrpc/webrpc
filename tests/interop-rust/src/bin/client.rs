use std::collections::BTreeMap;
use std::env;
use std::fmt::Debug;
use std::process::ExitCode;

use serde_json::json;
use webrpc_interop_rust::fixtures::SCHEMA_ERRORS;

#[rustfmt::skip]
#[path = "../test_client.gen.rs"]
mod api;

fn check<T: PartialEq + Debug>(name: &str, want: &T, got: &T) -> Result<(), String> {
    if want != got {
        return Err(format!("{name}: want {want:?}, got {got:?}"));
    }
    Ok(())
}

fn fixture_one() -> api::Simple {
    api::Simple {
        id: 1,
        name: "one".into(),
    }
}

fn fixture_two() -> api::Simple {
    api::Simple {
        id: 2,
        name: "two".into(),
    }
}

fn fixture_three() -> api::Simple {
    api::Simple {
        id: 3,
        name: "three".into(),
    }
}

fn fixture_john() -> api::User {
    api::User {
        id: 1,
        username: "John-Doe".into(),
        role: "admin".into(),
    }
}

fn fixture_complex() -> api::Complex {
    let john = fixture_john();
    api::Complex {
        meta: BTreeMap::from([("1".into(), json!("23")), ("2".into(), json!(24))]),
        meta_nested_example: BTreeMap::from([("1".into(), BTreeMap::from([("2".into(), 1)]))]),
        names_list: vec!["John".into(), "Alice".into(), "Jakob".into()],
        nums_list: vec![1, 2, 3, 4_534_643_543],
        double_array: vec![vec!["testing".into()], vec!["api".into()]],
        list_of_maps: vec![BTreeMap::from([
            ("john".into(), 1),
            ("alice".into(), 2),
            ("Jakob".into(), 251),
        ])],
        list_of_users: vec![john.clone()],
        map_of_users: BTreeMap::from([("admin".into(), john.clone())]),
        user: john,
        status: api::Status::Available,
    }
}

fn fixture_enum_list() -> Vec<api::Status> {
    vec![api::Status::Available, api::Status::NotAvailable]
}

fn fixture_enum_map() -> BTreeMap<api::Access, u64> {
    BTreeMap::from([(api::Access::Read, 1), (api::Access::Write, 2)])
}

async fn run(url: &str) -> Result<(), String> {
    let client = api::TestApiClient::new(url, reqwest::Client::new());

    client
        .get_empty()
        .await
        .map_err(|e| format!("GetEmpty failed: {e}"))?;

    match client.get_error().await {
        Ok(()) => return Err("GetError: expected an error".into()),
        Err(err) => {
            if err.code != api::WebrpcError::WEBRPC_ENDPOINT.code {
                return Err(format!("GetError: unexpected code {}", err.code));
            }
        }
    }

    let one = fixture_one();
    let two = fixture_two();
    let three = fixture_three();
    let complex = fixture_complex();
    let enum_list = fixture_enum_list();
    let enum_map = fixture_enum_map();

    let got_one = client
        .get_one()
        .await
        .map_err(|e| format!("GetOne failed: {e}"))?;
    check("GetOne", &one, &got_one)?;

    client
        .send_one(one.clone())
        .await
        .map_err(|e| format!("SendOne failed: {e}"))?;

    let got_multi = client
        .get_multi()
        .await
        .map_err(|e| format!("GetMulti failed: {e}"))?;
    check(
        "GetMulti",
        &(one.clone(), two.clone(), three.clone()),
        &got_multi,
    )?;

    client
        .send_multi(one, two, three)
        .await
        .map_err(|e| format!("SendMulti failed: {e}"))?;

    let got_complex = client
        .get_complex()
        .await
        .map_err(|e| format!("GetComplex failed: {e}"))?;
    check("GetComplex", &complex, &got_complex)?;

    client
        .send_complex(complex)
        .await
        .map_err(|e| format!("SendComplex failed: {e}"))?;

    let got_enum_list = client
        .get_enum_list()
        .await
        .map_err(|e| format!("GetEnumList failed: {e}"))?;
    check("GetEnumList", &enum_list, &got_enum_list)?;

    let got_enum_map = client
        .get_enum_map()
        .await
        .map_err(|e| format!("GetEnumMap failed: {e}"))?;
    check("GetEnumMap", &enum_map, &got_enum_map)?;

    for expected in SCHEMA_ERRORS {
        match client.get_schema_error(expected.code).await {
            Ok(()) => {
                return Err(format!(
                    "GetSchemaError({}): expected an error",
                    expected.code
                ));
            }
            Err(err) => {
                check(
                    &format!("GetSchemaError({}) name", expected.code),
                    &expected.name,
                    &err.name.as_ref(),
                )?;
                check(
                    &format!("GetSchemaError({}) code", expected.code),
                    &expected.code,
                    &err.code,
                )?;
                check(
                    &format!("GetSchemaError({}) message", expected.code),
                    &expected.message,
                    &err.message.as_ref(),
                )?;
                check(
                    &format!("GetSchemaError({}) status", expected.code),
                    &expected.http_status,
                    &err.http_status,
                )?;
                check(
                    &format!("GetSchemaError({}) cause", expected.code),
                    &expected.cause,
                    &err.cause.as_deref(),
                )?;
            }
        }
    }

    // File upload, download and echo (mirrors tests/client/client.go testFiles).
    let file_name = "test.bin";
    let file_content: &[u8] = b"webrpc interop test file\x00\x01\x02\xff\xfe binary content";
    let files_content: &[&[u8]] = &[b"first file", b"second file\x00\xff"];

    let uploaded_size = client
        .upload_file(
            file_name.into(),
            api::WebrpcFile {
                name: Some(file_name.into()),
                content_type: Some("application/octet-stream".into()),
                size: Some(file_content.len() as u64),
                body: api::FileBody::from_bytes(file_content),
            },
        )
        .await
        .map_err(|e| format!("UploadFile failed: {e}"))?;
    check("UploadFile", &(file_content.len() as u64), &uploaded_size)?;

    let upload_files = files_content
        .iter()
        .enumerate()
        .map(|(i, content)| api::WebrpcFile {
            name: Some(format!("file-{i}.bin")),
            content_type: Some("application/octet-stream".into()),
            size: Some(content.len() as u64),
            body: api::FileBody::from_bytes(*content),
        })
        .collect();
    let uploaded_count = client
        .upload_files(upload_files)
        .await
        .map_err(|e| format!("UploadFiles failed: {e}"))?;
    check(
        "UploadFiles",
        &(files_content.len() as u32),
        &uploaded_count,
    )?;

    let downloaded = client
        .download_file(file_name.into())
        .await
        .map_err(|e| format!("DownloadFile failed: {e}"))?;
    let downloaded_bytes = downloaded
        .body
        .bytes()
        .await
        .map_err(|e| format!("DownloadFile read failed: {e}"))?;
    check("DownloadFile", &file_content, &downloaded_bytes.as_ref())?;

    let echoed = client
        .echo_file(api::WebrpcFile {
            name: Some(file_name.into()),
            content_type: Some("application/octet-stream".into()),
            size: Some(file_content.len() as u64),
            body: api::FileBody::from_bytes(file_content),
        })
        .await
        .map_err(|e| format!("EchoFile failed: {e}"))?;
    let echoed_bytes = echoed
        .body
        .bytes()
        .await
        .map_err(|e| format!("EchoFile read failed: {e}"))?;
    check("EchoFile", &file_content, &echoed_bytes.as_ref())?;

    println!("RUST CLIENT INTEROP OK");
    Ok(())
}

#[tokio::main]
async fn main() -> ExitCode {
    let Some(url) = env::args().nth(1) else {
        eprintln!("usage: client <server-url>");
        return ExitCode::FAILURE;
    };

    if let Err(err) = run(&url).await {
        eprintln!("FAIL: {err}");
        return ExitCode::FAILURE;
    }

    ExitCode::SUCCESS
}
