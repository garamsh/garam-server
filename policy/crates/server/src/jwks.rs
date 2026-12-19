//! The issuer's signing keys, fetched from the `jwks_uri` its discovery
//! document names (ADR-0102) and kept current while the service runs.

use std::path::Path;
use std::sync::Arc;
use std::time::Duration;

use http_body_util::{BodyExt, Empty, Limited};
use hyper::body::Bytes;
use hyper::header::{CONNECTION, HOST};
use hyper::{Request, StatusCode};
use hyper_util::rt::TokioIo;
use rustls::ClientConfig;
use rustls::RootCertStore;
use rustls::crypto::aws_lc_rs::default_provider;
use rustls::pki_types::pem::PemObject;
use rustls::pki_types::{CertificateDer, ServerName};
use serde::Deserialize;
use tokio::io::{AsyncRead, AsyncWrite};
use tokio::net::TcpStream;
use tokio::sync::Notify;
use tokio_rustls::TlsConnector;

use crate::caller::{KeyStore, parse_keys};

/// How long one fetch, discovery or key set, may take in all.
pub(crate) const FETCH_WITHIN: Duration = Duration::from_secs(5);
/// The largest document an issuer may answer with.
const MAX_BODY_BYTES: usize = 64 * 1024;
/// The least time between two fetches, however many tokens name a key
/// the issuer does not hold.
pub const MIN_REFETCH: Duration = Duration::from_secs(60);
/// How soon a fetch is tried again while none has succeeded, so a
/// service that starts before its issuer does is ready soon after it.
const RETRY_UNTIL_READY: Duration = Duration::from_secs(5);
/// How often the keys are fetched with no token asking, so a key the
/// issuer retired does not stay trusted for good.
pub const ROUTINE_REFETCH: Duration = Duration::from_secs(60 * 60);

/// Why the issuer's keys could not be fetched. The cache is kept.
#[derive(Debug, thiserror::Error)]
pub enum FetchError {
    /// The issuer, or a URL it or the settings gave, is not an
    /// `https://<host>[:<port>]/<path>` URL, nor an `http://` one on
    /// `localhost`, `127.0.0.1`, `::1` or a name ending in `.localhost`.
    #[error("{0} is not an https URL, nor an http one on a localhost name")]
    NotHttps(String),
    /// The CA file cannot be read or holds no certificate.
    #[error("the CA file does not load")]
    Ca(#[source] Box<dyn std::error::Error + Send + Sync>),
    /// The connection, the handshake or the exchange failed.
    #[error("{url} could not be fetched")]
    Transport {
        /// What was asked.
        url: String,
        /// Why.
        #[source]
        source: Box<dyn std::error::Error + Send + Sync>,
    },
    /// It answered other than 200, or with more than the bound.
    #[error("{url} answered {detail}")]
    Answer {
        /// What was asked.
        url: String,
        /// What was wrong with the answer.
        detail: String,
    },
    /// The discovery document is not one the configured issuer gave.
    #[error("the discovery document does not name issuer {0} and a jwks_uri")]
    Discovery(String),
    /// The key set does not hold under the profile.
    #[error("the key set is refused")]
    Keys(#[source] crate::caller::KeysError),
}

#[derive(Debug, Deserialize)]
struct Discovery {
    issuer: String,
    jwks_uri: String,
}

/// Fetches the issuer's keys into the store a [`Verifier`](crate::Verifier)
/// reads: at start, when a token names a key the store lacks (no more
/// often than the interval), and routinely. A fetch that fails leaves
/// the store as it was.
pub struct KeyFetcher {
    issuer: String,
    fetch_base: Option<String>,
    store: Arc<KeyStore>,
    wanted: Arc<Notify>,
    connector: TlsConnector,
    routine_refetch: Duration,
}

impl KeyFetcher {
    pub(crate) fn new(
        issuer: &str,
        fetch_url: Option<&str>,
        ca_file: Option<&Path>,
        store: Arc<KeyStore>,
        wanted: Arc<Notify>,
    ) -> Result<Self, FetchError> {
        for url in std::iter::once(issuer).chain(fetch_url) {
            if split_url(url).is_none() {
                return Err(FetchError::NotHttps(url.to_owned()));
            }
        }
        let mut roots = RootCertStore::empty();
        match ca_file {
            Some(path) => {
                let certs = CertificateDer::pem_file_iter(path)
                    .map_err(|error| FetchError::Ca(Box::new(error)))?
                    .collect::<Result<Vec<_>, _>>()
                    .map_err(|error| FetchError::Ca(Box::new(error)))?;
                let (_, rejected) = roots.add_parsable_certificates(certs);
                if roots.is_empty() || rejected > 0 {
                    return Err(FetchError::Ca(
                        "no certificate, or one that parses not".into(),
                    ));
                }
            }
            None => {
                roots.add_parsable_certificates(rustls_native_certs::load_native_certs().certs);
            }
        }
        let mut config = ClientConfig::builder_with_provider(Arc::new(default_provider()))
            .with_safe_default_protocol_versions()
            .map_err(|error| FetchError::Ca(Box::new(error)))?
            .with_root_certificates(roots)
            .with_no_client_auth();
        config.alpn_protocols = vec![b"http/1.1".to_vec()];
        store.set_min_refetch(MIN_REFETCH);
        Ok(Self {
            issuer: issuer.to_owned(),
            fetch_base: fetch_url.map(|url| url.trim_end_matches('/').to_owned()),
            store,
            wanted,
            connector: TlsConnector::from(Arc::new(config)),
            routine_refetch: ROUTINE_REFETCH,
        })
    }

    /// Sets the least time between two fetches, and how often one is
    /// made unasked.
    #[must_use]
    pub fn every(mut self, at_least: Duration, routinely: Duration) -> Self {
        self.store.set_min_refetch(at_least);
        self.routine_refetch = routinely;
        self
    }

    /// Fetches until the task is dropped. A first fetch that fails is
    /// tried again after a few seconds, and the store answers
    /// not-ready until one succeeds.
    pub async fn run(self) {
        loop {
            self.store.begin_attempt();
            let fetched = self.fetch().await;
            self.store.finish_attempt();
            match fetched {
                Ok(()) => tracing::info!("fetched the issuer's keys"),
                Err(error) => tracing::warn!(error = ?error, "the issuer's keys were not fetched"),
            }
            if self.store.ready() {
                let _ = tokio::time::timeout(self.routine_refetch, self.wanted.notified()).await;
            } else {
                tokio::time::sleep(self.store.min_refetch().min(RETRY_UNTIL_READY)).await;
            }
        }
    }

    /// One fetch: discovery, then the key set it names, within
    /// a few seconds in all.
    pub async fn fetch(&self) -> Result<(), FetchError> {
        tokio::time::timeout(FETCH_WITHIN, self.fetch_once())
            .await
            .map_err(|_| FetchError::Answer {
                url: self.issuer.clone(),
                detail: "nothing in time".to_owned(),
            })?
    }

    async fn fetch_once(&self) -> Result<(), FetchError> {
        let base = self.fetch_base.as_deref().unwrap_or(&self.issuer);
        let url = format!(
            "{}/.well-known/openid-configuration",
            base.trim_end_matches('/')
        );
        let document: Discovery = serde_json::from_slice(&self.get(&url).await?)
            .map_err(|_| FetchError::Discovery(self.issuer.clone()))?;
        if document.issuer != self.issuer {
            return Err(FetchError::Discovery(self.issuer.clone()));
        }
        // Where the issuer's name is not an address this process can
        // dial, the key set is read under the address that is.
        let keys_url = match (
            &self.fetch_base,
            document.jwks_uri.strip_prefix(&self.issuer),
        ) {
            (Some(base), Some(rest)) => format!("{base}{rest}"),
            _ => document.jwks_uri,
        };
        let body = self.get(&keys_url).await?;
        let text = String::from_utf8(body)
            .map_err(|_| FetchError::Keys(crate::caller::KeysError::NotText))?;
        let keys = parse_keys(&text).map_err(FetchError::Keys)?;
        self.store.replace(keys);
        Ok(())
    }

    async fn get(&self, url: &str) -> Result<Vec<u8>, FetchError> {
        let target = split_url(url).ok_or_else(|| FetchError::NotHttps(url.to_owned()))?;
        let transport = |source: Box<dyn std::error::Error + Send + Sync>| FetchError::Transport {
            url: url.to_owned(),
            source,
        };
        let tcp = TcpStream::connect((target.host, target.port))
            .await
            .map_err(|e| transport(e.into()))?;
        if target.tls {
            let name =
                ServerName::try_from(target.host.to_owned()).map_err(|e| transport(e.into()))?;
            let tls = self
                .connector
                .connect(name, tcp)
                .await
                .map_err(|e| transport(e.into()))?;
            exchange(tls, &target, url).await
        } else {
            exchange(tcp, &target, url).await
        }
    }
}

async fn exchange<T>(io: T, target: &Target<'_>, url: &str) -> Result<Vec<u8>, FetchError>
where
    T: AsyncRead + AsyncWrite + Unpin + Send + 'static,
{
    let transport = |source: Box<dyn std::error::Error + Send + Sync>| FetchError::Transport {
        url: url.to_owned(),
        source,
    };
    let (mut sender, connection) = hyper::client::conn::http1::handshake(TokioIo::new(io))
        .await
        .map_err(|e| transport(e.into()))?;
    tokio::spawn(connection);
    let request = Request::get(target.path)
        .header(HOST, target.authority)
        .header(CONNECTION, "close")
        .body(Empty::<Bytes>::new())
        .map_err(|e| transport(e.into()))?;
    let response = sender
        .send_request(request)
        .await
        .map_err(|e| transport(e.into()))?;
    if response.status() != StatusCode::OK {
        return Err(FetchError::Answer {
            url: url.to_owned(),
            detail: response.status().to_string(),
        });
    }
    let body = Limited::new(response.into_body(), MAX_BODY_BYTES)
        .collect()
        .await
        .map_err(|_| FetchError::Answer {
            url: url.to_owned(),
            detail: format!("more than {MAX_BODY_BYTES} bytes"),
        })?;
    Ok(body.to_bytes().to_vec())
}

/// A URL this process may fetch, in its parts.
#[derive(Debug, PartialEq, Eq)]
struct Target<'a> {
    tls: bool,
    authority: &'a str,
    host: &'a str,
    port: u16,
    path: &'a str,
}

/// Whether `host` is one a development stack serves on, which may be
/// reached over http: the rule of the platform's issuer identity, with
/// the loopback addresses.
fn local_host(host: &str) -> bool {
    matches!(host, "localhost" | "127.0.0.1" | "::1") || host.ends_with(".localhost")
}

/// An `https://<authority>/<path>` URL, or an `http://` one whose host
/// is [`local_host`], in its parts. A URL with credentials, a fragment
/// or a space is none.
fn split_url(url: &str) -> Option<Target<'_>> {
    let (tls, rest) = match url.strip_prefix("https://") {
        Some(rest) => (true, rest),
        None => (false, url.strip_prefix("http://")?),
    };
    let split = rest.find('/').unwrap_or(rest.len());
    let (authority, path) = rest.split_at(split);
    let path = if path.is_empty() { "/" } else { path };
    if authority.contains(['@', ' ']) || path.contains(['#', ' ']) {
        return None;
    }
    let (host, port) = match authority.strip_prefix('[') {
        Some(inner) => {
            let (host, after) = inner.split_once(']')?;
            (host, after.strip_prefix(':'))
        }
        None => match authority.rsplit_once(':') {
            Some((host, port)) => (host, Some(port)),
            None => (authority, None),
        },
    };
    let port = match port {
        Some(port) => port.parse().ok()?,
        None if tls => 443,
        None => 80,
    };
    let local = local_host(host);
    (!host.is_empty() && (tls || local)).then_some(Target {
        tls,
        authority,
        host,
        port,
        path,
    })
}

#[cfg(test)]
mod tests {
    use super::{Target, split_url};

    fn target(url: &str) -> Option<(bool, &str, u16)> {
        split_url(url).map(
            |Target {
                 tls, host, port, ..
             }| (tls, host, port),
        )
    }

    #[test]
    fn https_is_accepted_for_any_host() {
        assert_eq!(
            target("https://a.test:8443/keys?x=1"),
            Some((true, "a.test", 8443))
        );
        assert_eq!(target("https://a.test"), Some((true, "a.test", 443)));
        assert_eq!(
            split_url("https://a.test:8443/keys?x=1").map(|t| (t.authority, t.path)),
            Some(("a.test:8443", "/keys?x=1"))
        );
    }

    #[test]
    fn http_is_accepted_on_a_localhost_name_alone() {
        for local in [
            "http://localhost:3001/api",
            "http://127.0.0.1:8080",
            "http://[::1]:8080/api",
            "http://garam.localhost:3001/api",
            "http://api.localhost/api",
        ] {
            assert!(target(local).is_some_and(|(tls, ..)| !tls), "{local}");
        }
        assert_eq!(target("http://[::1]:8080/api"), Some((false, "::1", 8080)));
        for other in [
            "http://a.test/api",
            "http://localhost.example/api",
            "http://notlocalhost/api",
            "http://127.0.0.2/api",
            "http://10.0.0.1/api",
            "http://localhost@a.test/api",
            "http://a.test/api?h=localhost",
            "http://.localhost.a.test/api",
        ] {
            assert_eq!(target(other), None, "{other}");
        }
    }

    #[test]
    fn a_url_with_credentials_a_fragment_or_no_host_is_none() {
        for refused in [
            "ftp://a.test/keys",
            "https://u:p@a.test/keys",
            "https:///keys",
            "https://a.test/keys#x",
            "https://a.test:port/keys",
        ] {
            assert_eq!(target(refused), None, "{refused}");
        }
    }
}
