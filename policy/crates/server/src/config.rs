use std::path::PathBuf;

/// A required setting that is not set.
#[derive(Debug, thiserror::Error)]
#[error("{0} is not set")]
pub struct ConfigError(&'static str);

/// `POLICY_DATABASE_URL`, all `policy migrate` reads.
pub fn database_url() -> Result<String, ConfigError> {
    required("POLICY_DATABASE_URL")
}

fn required(name: &'static str) -> Result<String, ConfigError> {
    std::env::var(name).map_err(|_| ConfigError(name))
}

/// What `policy serve` reads from its environment.
#[derive(Debug, Clone)]
pub struct Config {
    /// `POLICY_ADDR`, the address to listen on.
    pub addr: String,
    /// `POLICY_HEALTH_ADDR`, the address the probes answer on.
    pub health_addr: String,
    /// `POLICY_DATABASE_URL`.
    pub database_url: String,
    /// `POLICY_TOKEN_ISSUER`, the `iss` a caller's token must name.
    pub token_issuer: String,
    /// `POLICY_TOKEN_ISSUER_FETCH_URL`, where the issuer's discovery
    /// document is fetched when the issuer's name is not an address
    /// this process can dial, as in a development stack.
    pub token_issuer_fetch_url: Option<String>,
    /// `POLICY_TOKEN_ISSUER_CA_FILE`, the CA the issuer's https
    /// certificate chains to. Unset, the system's CAs are trusted.
    pub token_issuer_ca_file: Option<PathBuf>,
    /// `POLICY_OUTSIDE_SERVICES_FILE`, the JSON list of outside
    /// services registered to ask (ADR-0348). Unset, none is.
    pub outside_services_file: Option<PathBuf>,
    /// `POLICY_TLS_CERT_FILE`, the listener's certificate.
    pub tls_cert_file: PathBuf,
    /// `POLICY_TLS_KEY_FILE`, its private key.
    pub tls_key_file: PathBuf,
}

impl Config {
    /// Reads the environment, refusing to start without any setting.
    pub fn from_env() -> Result<Self, ConfigError> {
        Ok(Self {
            addr: required("POLICY_ADDR")?,
            health_addr: required("POLICY_HEALTH_ADDR")?,
            database_url: database_url()?,
            token_issuer: required("POLICY_TOKEN_ISSUER")?,
            token_issuer_fetch_url: required("POLICY_TOKEN_ISSUER_FETCH_URL").ok(),
            token_issuer_ca_file: required("POLICY_TOKEN_ISSUER_CA_FILE").ok().map(Into::into),
            outside_services_file: required("POLICY_OUTSIDE_SERVICES_FILE")
                .ok()
                .map(Into::into),
            tls_cert_file: required("POLICY_TLS_CERT_FILE")?.into(),
            tls_key_file: required("POLICY_TLS_KEY_FILE")?.into(),
        })
    }
}
