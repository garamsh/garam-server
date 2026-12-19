//! The keys the service verifies with come from the issuer's `jwks_uri`
//! (ADR-0102): fetched over https, kept while the issuer is away, and
//! fetched again for a key not yet known no more often than the
//! interval allows. The issuer here is a TLS listener of this test.

#![cfg(test)]

mod caller_tokens;

use std::fs;
use std::path::PathBuf;
use std::sync::Arc;
use std::sync::Mutex;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::time::Duration;

use caller_tokens::*;
use rcgen::{CertifiedKey, generate_simple_self_signed};
use rustls::ServerConfig;
use rustls::crypto::aws_lc_rs::default_provider;
use rustls::pki_types::pem::PemObject;
use rustls::pki_types::{CertificateDer, PrivateKeyDer};
use server::{FetchError, Refusal, Verifier};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpListener;
use tokio_rustls::TlsAcceptor;

/// An issuer: its keys now, whether it answers, and how many requests
/// reached it.
struct Issuer {
    url: String,
    ca: PathBuf,
    jwks: Mutex<String>,
    jwks_uri: Mutex<Option<String>>,
    name: Mutex<Option<String>>,
    plain: bool,
    up: AtomicBool,
    requests: AtomicUsize,
}

impl Issuer {
    async fn start(test: &str, jwks: String) -> Arc<Self> {
        Self::start_as(test, jwks, false).await
    }

    /// An issuer over plain http, as a development stack's is.
    async fn start_plain(test: &str, jwks: String) -> Arc<Self> {
        Self::start_as(test, jwks, true).await
    }

    async fn start_as(test: &str, jwks: String, plain: bool) -> Arc<Self> {
        let CertifiedKey { cert, signing_key } =
            generate_simple_self_signed(["127.0.0.1".to_owned()]).unwrap();
        let ca =
            std::env::temp_dir().join(format!("policy-jwks-{test}-{}.pem", std::process::id()));
        fs::write(&ca, cert.pem()).unwrap();
        let chain = CertificateDer::pem_slice_iter(cert.pem().as_bytes())
            .collect::<Result<Vec<_>, _>>()
            .unwrap();
        let key = PrivateKeyDer::from_pem_slice(signing_key.serialize_pem().as_bytes()).unwrap();
        let config = ServerConfig::builder_with_provider(Arc::new(default_provider()))
            .with_safe_default_protocol_versions()
            .unwrap()
            .with_no_client_auth()
            .with_single_cert(chain, key)
            .unwrap();
        let acceptor = TlsAcceptor::from(Arc::new(config));
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let issuer = Arc::new(Self {
            url: format!(
                "{}://127.0.0.1:{}",
                if plain { "http" } else { "https" },
                listener.local_addr().unwrap().port()
            ),
            ca,
            jwks: Mutex::new(jwks),
            jwks_uri: Mutex::new(None),
            name: Mutex::new(None),
            plain,
            up: AtomicBool::new(true),
            requests: AtomicUsize::new(0),
        });
        let serving = Arc::clone(&issuer);
        tokio::spawn(async move {
            loop {
                let (tcp, _) = listener.accept().await.unwrap();
                let (acceptor, issuer) = (acceptor.clone(), Arc::clone(&serving));
                tokio::spawn(async move { issuer.answer(acceptor, tcp).await });
            }
        });
        issuer
    }

    async fn answer(&self, acceptor: TlsAcceptor, tcp: tokio::net::TcpStream) {
        self.requests.fetch_add(1, Ordering::SeqCst);
        if !self.up.load(Ordering::SeqCst) {
            return;
        }
        if self.plain {
            return self.respond(tcp).await;
        }
        let Ok(tls) = acceptor.accept(tcp).await else {
            return;
        };
        self.respond(tls).await;
    }

    async fn respond<S: AsyncReadExt + AsyncWriteExt + Unpin>(&self, mut tls: S) {
        let mut request = Vec::new();
        let mut chunk = [0; 1024];
        while !request.windows(4).any(|window| window == b"\r\n\r\n") {
            match tls.read(&mut chunk).await {
                Ok(0) | Err(_) => return,
                Ok(read) => request.extend_from_slice(&chunk[..read]),
            }
        }
        let request = String::from_utf8_lossy(&request);
        let path = request.split_whitespace().nth(1).unwrap_or_default();
        let body = if path == "/.well-known/openid-configuration" {
            let name = self
                .name
                .lock()
                .unwrap()
                .clone()
                .unwrap_or(self.url.clone());
            let uri = self
                .jwks_uri
                .lock()
                .unwrap()
                .clone()
                .unwrap_or_else(|| format!("{name}/keys"));
            serde_json::json!({"issuer": name, "jwks_uri": uri}).to_string()
        } else if path == "/keys" {
            self.jwks.lock().unwrap().clone()
        } else {
            let _ = tls
                .write_all(
                    b"HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n",
                )
                .await;
            return;
        };
        let response = format!(
            "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{body}",
            body.len()
        );
        let _ = tls.write_all(response.as_bytes()).await;
        let _ = tls.shutdown().await;
    }

    fn requests(&self) -> usize {
        self.requests.load(Ordering::SeqCst)
    }

    fn claims(&self) -> Claims {
        Claims {
            iss: self.url.clone(),
            ..claims()
        }
    }

    /// A verifier fetching from this issuer under `interval`, and the
    /// running fetch.
    fn verifier(&self, at_least: Duration) -> Verifier {
        let (verifier, fetcher) = Verifier::discovering(&self.url, None, Some(&self.ca)).unwrap();
        tokio::spawn(fetcher.every(at_least, Duration::from_secs(3600)).run());
        verifier
    }
}

impl Drop for Issuer {
    fn drop(&mut self) {
        let _ = fs::remove_file(&self.ca);
    }
}

/// Retries `token` until it verifies or five seconds pass, as a caller
/// whose first request named a key not yet fetched would.
async fn verifies_within_seconds(verifier: &Verifier, token: &str) -> bool {
    for _ in 0..100 {
        if verifier.verify(token).is_ok() {
            return true;
        }
        tokio::time::sleep(Duration::from_millis(50)).await;
    }
    false
}

#[tokio::test]
async fn a_token_signed_with_a_key_published_after_start_verifies_without_a_restart() {
    let old = signer();
    let new = Signer::new("next");
    let issuer = Issuer::start("rotation", jwks(&[old])).await;
    let verifier = issuer.verifier(Duration::from_millis(50));
    assert!(verifies_within_seconds(&verifier, &old.sign(&issuer.claims())).await);

    let token = new.sign(&issuer.claims());
    assert!(matches!(verifier.verify(&token), Err(Refusal::UnknownKey)));
    *issuer.jwks.lock().unwrap() = jwks(&[old, &new]);

    assert!(verifies_within_seconds(&verifier, &token).await);
    assert!(verifier.verify(&old.sign(&issuer.claims())).is_ok());
}

#[tokio::test]
async fn a_token_verifies_while_the_issuer_is_away() {
    let issuer = Issuer::start("away", jwks(&[signer()])).await;
    let verifier = issuer.verifier(Duration::from_millis(50));
    let token = signer().sign(&issuer.claims());
    assert!(verifies_within_seconds(&verifier, &token).await);

    issuer.up.store(false, Ordering::SeqCst);
    let before = issuer.requests();
    // A key the issuer lacks asks for a fetch, which fails.
    let unknown = Signer::new("unknown").sign(&issuer.claims());
    assert!(verifier.verify(&unknown).is_err());
    for _ in 0..100 {
        if issuer.requests() > before {
            break;
        }
        tokio::time::sleep(Duration::from_millis(50)).await;
    }
    assert!(issuer.requests() > before, "no fetch was tried");
    tokio::time::sleep(Duration::from_millis(200)).await;

    assert!(verifier.verify(&signer().sign(&issuer.claims())).is_ok());
}

#[tokio::test]
async fn a_token_naming_keys_the_issuer_lacks_does_not_raise_the_requests_to_it() {
    let issuer = Issuer::start("flood", jwks(&[signer()])).await;
    let verifier = issuer.verifier(Duration::from_secs(3600));
    assert!(verifies_within_seconds(&verifier, &signer().sign(&issuer.claims())).await);
    let settled = issuer.requests();

    let stranger = Signer::new("stranger");
    for count in 0..200 {
        let token = stranger.sign_as(&format!("unknown-{count}"), &issuer.claims());
        assert!(matches!(verifier.verify(&token), Err(Refusal::UnknownKey)));
    }
    tokio::time::sleep(Duration::from_millis(500)).await;

    assert_eq!(issuer.requests(), settled);
}

#[tokio::test]
async fn until_a_fetch_succeeds_every_token_is_refused_as_not_ready_and_then_it_is_fetched() {
    let issuer = Issuer::start("late", jwks(&[signer()])).await;
    issuer.up.store(false, Ordering::SeqCst);
    let verifier = issuer.verifier(Duration::from_millis(50));
    let token = signer().sign(&issuer.claims());
    tokio::time::sleep(Duration::from_millis(200)).await;
    assert!(matches!(verifier.verify(&token), Err(Refusal::NotReady)));

    issuer.up.store(true, Ordering::SeqCst);
    assert!(verifies_within_seconds(&verifier, &token).await);
}

#[tokio::test]
async fn http_is_accepted_for_neither_the_issuer_nor_the_key_set_beyond_a_localhost_name() {
    assert!(matches!(
        Verifier::discovering("http://issuer.test", None, None),
        Err(FetchError::NotHttps(_))
    ));

    let issuer = Issuer::start("plain", jwks(&[signer()])).await;
    *issuer.jwks_uri.lock().unwrap() = Some("http://issuer.test/keys".to_owned());
    let (verifier, fetcher) = Verifier::discovering(&issuer.url, None, Some(&issuer.ca)).unwrap();
    assert!(matches!(
        fetcher.fetch().await,
        Err(FetchError::NotHttps(_))
    ));
    let token = signer().sign(&issuer.claims());
    assert!(matches!(verifier.verify(&token), Err(Refusal::NotReady)));
}

#[tokio::test]
async fn an_issuer_the_configured_ca_does_not_vouch_for_is_not_trusted() {
    let issuer = Issuer::start("stranger-ca", jwks(&[signer()])).await;
    let other = Issuer::start("other-ca", jwks(&[signer()])).await;
    let (verifier, fetcher) = Verifier::discovering(&issuer.url, None, Some(&other.ca)).unwrap();
    assert!(matches!(
        fetcher.fetch().await,
        Err(FetchError::Transport { .. })
    ));
    let token = signer().sign(&issuer.claims());
    assert!(matches!(verifier.verify(&token), Err(Refusal::NotReady)));
}

#[tokio::test(flavor = "multi_thread")]
async fn the_first_request_naming_a_rotated_in_key_passes_on_that_request() {
    let old = signer();
    let new = Signer::new("next");
    let issuer = Issuer::start("first-request", jwks(&[old])).await;
    let verifier = issuer.verifier(Duration::from_millis(50));
    assert!(verifies_within_seconds(&verifier, &old.sign(&issuer.claims())).await);

    *issuer.jwks.lock().unwrap() = jwks(&[old, &new]);
    // Past the least interval, so the issuer is asked again.
    tokio::time::sleep(Duration::from_millis(150)).await;

    let token = new.sign(&issuer.claims());
    assert!(verifier.verify(&token).is_ok());
}

#[tokio::test(flavor = "multi_thread")]
async fn a_key_named_within_the_interval_is_refused_without_asking_the_issuer() {
    let old = signer();
    let new = Signer::new("next");
    let issuer = Issuer::start("within", jwks(&[old])).await;
    let verifier = issuer.verifier(Duration::from_secs(3600));
    assert!(verifies_within_seconds(&verifier, &old.sign(&issuer.claims())).await);
    *issuer.jwks.lock().unwrap() = jwks(&[old, &new]);
    let settled = issuer.requests();

    let token = new.sign(&issuer.claims());
    assert!(matches!(verifier.verify(&token), Err(Refusal::UnknownKey)));
    assert_eq!(issuer.requests(), settled);
}

#[tokio::test]
async fn keys_are_fetched_over_http_from_a_localhost_issuer() {
    let issuer = Issuer::start_plain("http", jwks(&[signer()])).await;
    let (verifier, fetcher) = Verifier::discovering(&issuer.url, None, None).unwrap();
    fetcher.fetch().await.unwrap();
    assert!(verifier.verify(&signer().sign(&issuer.claims())).is_ok());
}

#[tokio::test]
async fn an_issuer_named_by_an_address_this_process_cannot_dial_is_fetched_at_the_fetch_url() {
    let issuer = Issuer::start_plain("fetch-url", jwks(&[signer()])).await;
    let name = "http://garam.localhost:9/api";
    *issuer.name.lock().unwrap() = Some(name.to_owned());
    let (verifier, fetcher) = Verifier::discovering(name, Some(&issuer.url), None).unwrap();
    fetcher.fetch().await.unwrap();
    let claims = Claims {
        iss: name.to_owned(),
        ..claims()
    };
    assert!(verifier.verify(&signer().sign(&claims)).is_ok());

    // Without the fetch URL the name is dialled, where nothing listens.
    let (_, unreachable) = Verifier::discovering(name, None, None).unwrap();
    assert!(matches!(
        unreachable.fetch().await,
        Err(FetchError::Transport { .. })
    ));
}
