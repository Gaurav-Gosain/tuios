//! The conformance adapter (section 13.2 of the spec). The binary
//! trp-conform serves it on its standard input and output:
//!
//! ```sh
//! cd trp
//! go run ./cmd/trpconform -- PATH/TO/trp-conform
//! ```

use serde_json::{json, Value};

use crate::frame;
use crate::messages::with_message;
use crate::wire::{Message, Visitor};

/// The name the adapter gives in its hello answer.
pub const NAME: &str = "tuios-trp (Rust)";

struct Roundtrip<'a>(&'a str);

impl Visitor for Roundtrip<'_> {
    type Out = Result<Value, String>;
    fn visit<M: Message>(self) -> Self::Out {
        let raw = hex::decode(self.0).map_err(|e| e.to_string())?;
        let m = M::decode(&raw).map_err(|e| e.to_string())?;
        Ok(json!({ "hex": hex::encode(m.encode()) }))
    }
}

struct Decode<'a>(&'a str);

impl Visitor for Decode<'_> {
    type Out = Result<Value, String>;
    fn visit<M: Message>(self) -> Self::Out {
        let raw = hex::decode(self.0).map_err(|e| e.to_string())?;
        let m = M::decode(&raw).map_err(|e| e.to_string())?;
        Ok(json!({ "value": m.to_json() }))
    }
}

struct Encode<'a>(&'a Value);

impl Visitor for Encode<'_> {
    type Out = Result<Value, String>;
    fn visit<M: Message>(self) -> Self::Out {
        let m = M::from_json(self.0)?;
        Ok(json!({ "hex": hex::encode(m.encode()) }))
    }
}

/// Answers one request. The id is added by [serve_line].
pub fn answer(req: &Value) -> Result<Value, String> {
    let op = req.get("op").and_then(Value::as_str).unwrap_or("");
    let message = req.get("message").and_then(Value::as_str).unwrap_or("");
    let hex_in = req.get("hex").and_then(Value::as_str).unwrap_or("");
    let none = || "unknown message".to_string();
    match op {
        "hello" => Ok(json!({ "name": NAME, "ops": ["roundtrip", "decode", "encode", "frames"] })),
        "roundtrip" => with_message(message, Roundtrip(hex_in)).unwrap_or_else(|| Err(none())),
        "decode" => with_message(message, Decode(hex_in)).unwrap_or_else(|| Err(none())),
        "encode" => {
            let empty = json!({});
            let value = req.get("value").filter(|v| !v.is_null()).unwrap_or(&empty);
            with_message(message, Encode(value)).unwrap_or_else(|| Err(none()))
        }
        "frames" => {
            let raw = hex::decode(hex_in).map_err(|e| e.to_string())?;
            let frames = frame::split(&raw).map_err(|e| e.to_string())?;
            let out: Vec<Value> = frames
                .iter()
                .map(|f| json!({ "type": f.typ, "body_hex": hex::encode(&f.body) }))
                .collect();
            Ok(json!({ "frames": out }))
        }
        _ => Err("unknown op".to_string()),
    }
}

/// Answers one line of the adapter protocol with one line, without the
/// newline. Every refusal is an answer, never a crash.
pub fn serve_line(line: &str) -> String {
    let (id, resp) = match serde_json::from_str::<Value>(line) {
        Err(_) => (Value::from(0), Err("request is not JSON".to_string())),
        Ok(req) => (req.get("id").cloned().unwrap_or(Value::from(0)), answer(&req)),
    };
    let mut out = match resp {
        Ok(v) => v,
        Err(e) => json!({ "error": if e.is_empty() { "refused".to_string() } else { e } }),
    };
    out["id"] = id;
    out.to_string()
}
