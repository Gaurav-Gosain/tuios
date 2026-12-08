//! The errors of the SDK.

use std::fmt;

use serde_json::Value;

/// An error of the SDK. It is Clone, so a session that ends can give the same
/// reason to every caller that waits on it.
#[derive(Clone, Debug)]
pub enum Error {
    /// The key of the server does not match the pin, or the server did not
    /// agree to ALPN tuios/1.
    PinMismatch(String),
    /// The server accepted none of the keys.
    NotAuthorized(String),
    /// The server broke the protocol.
    Protocol(String),
    /// The connection closed. code is the close code of the peer, when it
    /// gave one (section 11 of the spec).
    Closed {
        message: String,
        code: Option<u64>,
        reason: String,
    },
    /// A verb failed. message is the error text, result the error object of
    /// the daemon when it sent one.
    Verb {
        verb: String,
        message: String,
        result: Option<Value>,
    },
    /// The daemon refused the stream-pane verb.
    StreamRefused { message: String, error: Option<Value> },
    /// A wait took longer than its limit.
    Timeout(String),
    /// A key could not be read or could not sign.
    Key(String),
    /// A bad argument, such as a target that is not a tuios:// URI.
    Invalid(String),
    /// An I/O error.
    Io(String),
    /// The input log did not take an Input: too much input waits for the
    /// server. The Input has no seq and was not sent. Drop it, or try again
    /// after an ack.
    InputFull,
}

impl Error {
    /// The code of the daemon error object of a failed verb, such as
    /// "session_not_found".
    pub fn code(&self) -> Option<&str> {
        match self {
            Error::Verb { result: Some(r), .. } | Error::StreamRefused { error: Some(r), .. } => r.get("code").and_then(Value::as_str),
            _ => None,
        }
    }

    pub(crate) fn closed(message: impl Into<String>) -> Self {
        Error::Closed {
            message: message.into(),
            code: None,
            reason: String::new(),
        }
    }
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Error::PinMismatch(m)
            | Error::NotAuthorized(m)
            | Error::Protocol(m)
            | Error::Timeout(m)
            | Error::Key(m)
            | Error::Invalid(m)
            | Error::Io(m) => f.write_str(m),
            Error::InputFull => f.write_str("too much input waits for the server"),
            Error::Closed { message, .. } => f.write_str(message),
            Error::Verb { verb, message, .. } => write!(f, "{verb}: {message}"),
            Error::StreamRefused { message, .. } => write!(f, "stream-pane: {message}"),
        }
    }
}

impl std::error::Error for Error {}

impl From<std::io::Error> for Error {
    fn from(e: std::io::Error) -> Self {
        Error::Io(e.to_string())
    }
}

impl From<crate::wire::DecodeError> for Error {
    fn from(e: crate::wire::DecodeError) -> Self {
        Error::Protocol(format!("a malformed message: {e}"))
    }
}

/// A Result of the SDK.
pub type Result<T, E = Error> = std::result::Result<T, E>;
