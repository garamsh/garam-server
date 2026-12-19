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
use tokio::net::TcpStream;
use tokio::sync::Notify;
use tokio_rustls::TlsConnector;

use crate::caller::{KeyStore, parse_keys};

/// How long one fetch, discovery or key set, may take in all.
const FETCH_WITHIN: Duration = Duration::from_secs(5);
/// The largest document an issuer may answer with.
const MAX_BODY_BYTES: usize = 64 * 1024;
/// The least time between two fetches, however many tokens name a key
/// the issuer does not hold.
pub const MIN_REFETCH: Duration = Duration::from_secs(60);
/// How often the keys are fetched with no token asking, so a key the
/// issuer retired does not stay trusted for good.
pub const ROUTINE_REFETCH: Duration = Duration::from_secs(60 * 60);

/// Why the issuer's keys could not be fetched. The cache is kept.
#[derive(Debug, thiserror::Error)]
pub enum FetchError {
    /// The issuer, or the URL its discovery document gave, is not an
    /// `https://<host>[:<port>]/<path>` URL.
    #[error("{0} is not an https URL")]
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

/// Fetches the issuer's keys into the store a [`Verifier`](crate::Verifier) reads, at start and then when
/// a token names a key the store lacks, no more often than the
/// interval, and routinely. A fetch that fails leaves the store as it
/// was.
pub struct KeyFetcher {
    issuer: String,
    store: Arc<KeyStore>,
    wanted: Arc<Notify>,
    connector: TlsConnector,
    min_refetch: Duration,
    routine_refetch: Duration,
}

impl KeyFetcher {
    pub(crate) fn new(
        issuer: &str,
        ca_file: Option<&Path>,
        store: Arc<KeyStore>,
        wanted: Arc<Notify>,
    ) -> Result<Self, FetchError> {
        if split_https(issuer).is_none() {
            return Err(FetchError::NotHttps(issuer.to_owned()));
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
        Ok(Self {
            issuer: issuer.to_owned(),
            store,
            wanted,
            connector: TlsConnector::from(Arc::new(config)),
            min_refetch: MIN_REFETCH,
            routine_refetch: ROUTINE_REFETCH,
        })
    }

    /// Sets the least time between two fetches, and how often one is
    /// made unasked.
    #[must_use]
    pub const fn every(mut self, at_least: Duration, routinely: Duration) -> Self {
        self.min_refetch = at_least;
        self.routine_refetch = routinely;
        self
    }

    /// Fetches until the task is dropped. A first fetch that fails is
    /// tried again after the least interval, and the store answers
    /// not-ready until one succeeds.
    pub async fn run(self) {
        loop {
            match self.fetch().await {
                Ok(()) => tracing::info!("fetched the issuer's keys"),
                Err(error) => tracing::warn!(error = ?error, "the issuer's keys were not fetched"),
            }
            tokio::time::sleep(self.min_refetch).await;
            if self.store.ready() {
                let _ = tokio::time::timeout(self.routine_refetch, self.wanted.notified()).await;
            }
        }
    }

    /// One fetch: discovery, then the key set it names.
    pub async fn fetch(&self) -> Result<(), FetchError> {
        let url = format!(
            "{}/.well-known/openid-configuration",
            self.issuer.trim_end_matches('/')
        );
        let document: Discovery = serde_json::from_slice(&self.get(&url).await?)
            .map_err(|_| FetchError::Discovery(self.issuer.clone()))?;
        if document.issuer != self.issuer {
            return Err(FetchError::Discovery(self.issuer.clone()));
        }
        let body = self.get(&document.jwks_uri).await?;
        let text = String::from_utf8(body)
            .map_err(|_| FetchError::Keys(crate::caller::KeysError::NotText))?;
        let keys = parse_keys(&text).map_err(FetchError::Keys)?;
        self.store.replace(keys);
        Ok(())
    }

    async fn get(&self, url: &str) -> Result<Vec<u8>, FetchError> {
        let transport = |source: Box<dyn std::error::Error + Send + Sync>| FetchError::Transport {
            url: url.to_owned(),
            source,
        };
        let (authority, path) =
            split_https(url).ok_or_else(|| FetchError::NotHttps(url.to_owned()))?;
        let exchange = async {
            let (host, port) = match authority.rsplit_once(':') {
                Some((host, port)) => (host, port.parse::<u16>().map_err(|e| transport(e.into()))?),
                None => (authority, 443),
            };
            let name = ServerName::try_from(host.to_owned()).map_err(|e| transport(e.into()))?;
            let tcp = TcpStream::connect((host, port))
                .await
                .map_err(|e| transport(e.into()))?;
            let tls = self
                .connector
                .connect(name, tcp)
                .await
                .map_err(|e| transport(e.into()))?;
            let (mut sender, connection) = hyper::client::conn::http1::handshake(TokioIo::new(tls))
                .await
                .map_err(|e| transport(e.into()))?;
            tokio::spawn(connection);
            let request = Request::get(path)
                .header(HOST, authority)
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
        };
        tokio::time::timeout(FETCH_WITHIN, exchange)
            .await
            .map_err(|_| FetchError::Answer {
                url: url.to_owned(),
                detail: "nothing in time".to_owned(),
            })?
    }
}

/// An `https://<authority>/<path>` URL as its authority and its path
/// with query. A URL with credentials or a fragment is none.
fn split_https(url: &str) -> Option<(&str, &str)> {
    let rest = url.strip_prefix("https://")?;
    let split = rest.find('/').unwrap_or(rest.len());
    let (authority, path) = rest.split_at(split);
    let path = if path.is_empty() { "/" } else { path };
    let bad =
        authority.is_empty() || authority.contains(['@', '[', ' ']) || path.contains(['#', ' ']);
    (!bad).then_some((authority, path))
}

#[cfg(test)]
mod tests {
    use super::split_https;

    #[test]
    fn only_a_plain_https_url_splits() {
        assert_eq!(
            split_https("https://a.test:8443/keys?x=1"),
            Some(("a.test:8443", "/keys?x=1"))
        );
        assert_eq!(split_https("https://a.test"), Some(("a.test", "/")));
        for refused in [
            "http://a.test/keys",
            "https://u:p@a.test/keys",
            "https:///keys",
            "https://a.test/keys#x",
        ] {
            assert_eq!(split_https(refused), None, "{refused}");
        }
    }
}
