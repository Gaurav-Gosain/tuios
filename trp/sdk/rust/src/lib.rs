//! A client of the tuios remote protocol (TRP), version 1.
//!
//! See docs/protocol/TRP.md for the protocol, and README.md for a guide.

pub mod client;
pub mod conform;
pub mod error;
pub mod frame;
#[rustfmt::skip]
pub mod messages;
pub mod panes;
pub mod sshsig;
pub mod transport;
pub mod wire;

pub use client::{check_node, parse_target, Client, ConnectOptions, EventStream};
pub use error::{Error, Result};
pub use panes::{InputLog, InputStream, PaneFrame, PaneOutput, PaneStream, StreamPaneOptions};
pub use sshsig::{agent_signers, default_signers, load_key, load_key_with_passphrase, Signer};
pub use transport::Pin;
