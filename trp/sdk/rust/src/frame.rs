//! Frames (section 3 of the spec): a varint type, a varint length and a body.

use std::fmt;

use tokio::io::{AsyncRead, AsyncReadExt};

pub use crate::messages::{Family, FrameType};
use crate::wire::{put_varint, Message};

/// The most bytes a frame body may hold: 1 MiB.
pub const MAX_BODY: usize = 1 << 20;

/// One frame.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Frame {
    pub typ: u64,
    pub body: Vec<u8>,
}

impl Frame {
    /// Reports a frame of type t, a value of [FrameType].
    pub fn is(&self, t: i32) -> bool {
        self.typ == t as u64
    }

    /// Decodes the body as message M.
    pub fn decode<M: Message>(&self) -> Result<M, crate::wire::DecodeError> {
        M::decode(&self.body)
    }
}

/// Why a byte stream does not split into frames.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum FrameError {
    /// The stream ends inside a frame.
    Truncated,
    /// A varint of the header is longer than its shortest form, or longer
    /// than 10 bytes.
    BadVarint,
    /// The body is over [MAX_BODY].
    TooLarge(u64),
}

impl fmt::Display for FrameError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            FrameError::Truncated => f.write_str("the stream ends inside a frame"),
            FrameError::BadVarint => f.write_str("a frame header holds a varint that is not in its shortest form"),
            FrameError::TooLarge(n) => write!(f, "a frame body of {n} bytes is over the limit of 1 MiB"),
        }
    }
}

impl std::error::Error for FrameError {}

/// Returns the bytes of a frame.
pub fn encode(typ: u64, body: &[u8]) -> Vec<u8> {
    let mut b = Vec::with_capacity(body.len() + 6);
    put_varint(&mut b, typ);
    put_varint(&mut b, body.len() as u64);
    b.extend_from_slice(body);
    b
}

/// Returns the bytes of a frame that carries m.
///
/// # Panics
///
/// When M has no frame type.
pub fn encode_message<M: Message>(m: &M) -> Vec<u8> {
    let t = M::FRAME_TYPE.unwrap_or_else(|| panic!("{} is not a frame body", M::NAME));
    encode(t, &m.encode())
}

/// Reads a varint of a frame header from buf. None means buf ends first.
fn header_varint(buf: &[u8]) -> Result<Option<(u64, usize)>, FrameError> {
    let mut v: u64 = 0;
    for i in 0..10 {
        let Some(&c) = buf.get(i) else {
            return Ok(None);
        };
        if i == 9 && c > 1 {
            return Err(FrameError::BadVarint);
        }
        v |= ((c & 0x7f) as u64) << (7 * i);
        if c < 0x80 {
            if i > 0 && c == 0 {
                return Err(FrameError::BadVarint);
            }
            return Ok(Some((v, i + 1)));
        }
    }
    Err(FrameError::BadVarint)
}

/// Reads the first frame of buf. It returns the frame and the count of bytes
/// it took, or None when buf holds only a part of a frame.
pub fn parse(buf: &[u8]) -> Result<Option<(Frame, usize)>, FrameError> {
    let Some((typ, a)) = header_varint(buf)? else {
        return Ok(None);
    };
    let Some((len, b)) = header_varint(&buf[a..])? else {
        return Ok(None);
    };
    if len > MAX_BODY as u64 {
        return Err(FrameError::TooLarge(len));
    }
    let start = a + b;
    let end = start + len as usize;
    if buf.len() < end {
        return Ok(None);
    }
    Ok(Some((
        Frame {
            typ,
            body: buf[start..end].to_vec(),
        },
        end,
    )))
}

/// Splits a whole byte stream into frames.
pub fn split(mut buf: &[u8]) -> Result<Vec<Frame>, FrameError> {
    let mut out = Vec::new();
    while !buf.is_empty() {
        let Some((f, n)) = parse(buf)? else {
            return Err(FrameError::Truncated);
        };
        out.push(f);
        buf = &buf[n..];
    }
    Ok(out)
}

async fn read_varint<R: AsyncRead + Unpin>(r: &mut R, first: Option<u8>) -> std::io::Result<u64> {
    let mut v: u64 = 0;
    for i in 0..10 {
        let c = match (i, first) {
            (0, Some(c)) => c,
            _ => r.read_u8().await.map_err(|e| {
                if e.kind() == std::io::ErrorKind::UnexpectedEof {
                    invalid(FrameError::Truncated)
                } else {
                    e
                }
            })?,
        };
        if i == 9 && c > 1 {
            return Err(invalid(FrameError::BadVarint));
        }
        v |= ((c & 0x7f) as u64) << (7 * i);
        if c < 0x80 {
            if i > 0 && c == 0 {
                return Err(invalid(FrameError::BadVarint));
            }
            return Ok(v);
        }
    }
    Err(invalid(FrameError::BadVarint))
}

fn invalid(e: FrameError) -> std::io::Error {
    std::io::Error::new(std::io::ErrorKind::InvalidData, e)
}

/// Reads one frame from r. It returns None at the end of the stream, when the
/// stream ends between frames. A stream that ends inside a frame, or a frame
/// that breaks the rules of section 3.1, is an error of kind InvalidData.
pub async fn read<R: AsyncRead + Unpin>(r: &mut R) -> std::io::Result<Option<Frame>> {
    let mut first = [0u8; 1];
    if r.read(&mut first).await? == 0 {
        return Ok(None);
    }
    let typ = read_varint(r, Some(first[0])).await?;
    let len = read_varint(r, None).await?;
    if len > MAX_BODY as u64 {
        return Err(invalid(FrameError::TooLarge(len)));
    }
    let mut body = vec![0u8; len as usize];
    r.read_exact(&mut body).await.map_err(|e| {
        if e.kind() == std::io::ErrorKind::UnexpectedEof {
            invalid(FrameError::Truncated)
        } else {
            e
        }
    })?;
    Ok(Some(Frame { typ, body }))
}
