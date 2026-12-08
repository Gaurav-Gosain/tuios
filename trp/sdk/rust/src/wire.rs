//! The protobuf wire format of the TRP messages.
//!
//! [Message::encode] writes the canonical form of section 3.3 of the spec:
//! fields in number order, proto3 defaults left out, a set message field
//! written even when it is empty. [Message::decode] reads any valid protobuf
//! input: fields in any order, a field more than once, unknown fields of
//! every wire type, groups, and known fields with the wrong wire type, which
//! it skips as unknown.

use std::fmt;

use serde_json::Value;

/// The wire type of a varint field.
pub const VARINT: u8 = 0;
/// The wire type of an 8-byte field.
pub const FIXED64: u8 = 1;
/// The wire type of a length-delimited field.
pub const BYTES: u8 = 2;
/// The wire type that starts a group.
pub const START_GROUP: u8 = 3;
/// The wire type that ends a group.
pub const END_GROUP: u8 = 4;
/// The wire type of a 4-byte field.
pub const FIXED32: u8 = 5;

/// The highest field number protobuf allows.
pub const MAX_FIELD: u64 = (1 << 29) - 1;
/// How deep messages and groups may nest.
pub const MAX_DEPTH: usize = 100;

/// Why bytes do not decode.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct DecodeError(pub String);

impl DecodeError {
    pub fn new(msg: impl Into<String>) -> Self {
        DecodeError(msg.into())
    }
}

impl fmt::Display for DecodeError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl std::error::Error for DecodeError {}

/// Appends v as a varint.
pub fn put_varint(b: &mut Vec<u8>, mut v: u64) {
    while v >= 0x80 {
        b.push((v as u8) | 0x80);
        v >>= 7;
    }
    b.push(v as u8);
}

/// Appends a field tag.
pub fn put_tag(b: &mut Vec<u8>, num: u32, wt: u8) {
    put_varint(b, ((num as u64) << 3) | wt as u64);
}

/// Appends a length-delimited field.
pub fn put_bytes_field(b: &mut Vec<u8>, num: u32, data: &[u8]) {
    put_tag(b, num, BYTES);
    put_varint(b, data.len() as u64);
    b.extend_from_slice(data);
}

/// A cursor over the bytes of one message.
pub struct Reader<'a> {
    buf: &'a [u8],
    pos: usize,
}

impl<'a> Reader<'a> {
    pub fn new(buf: &'a [u8]) -> Self {
        Reader { buf, pos: 0 }
    }

    pub fn done(&self) -> bool {
        self.pos >= self.buf.len()
    }

    /// Reads a varint of at most 10 bytes. A longer form than needed is valid.
    pub fn varint(&mut self) -> Result<u64, DecodeError> {
        let mut v: u64 = 0;
        for i in 0..10 {
            let Some(&c) = self.buf.get(self.pos) else {
                return Err(DecodeError::new("truncated varint"));
            };
            self.pos += 1;
            if i == 9 && c > 1 {
                return Err(DecodeError::new("varint overflows 64 bits"));
            }
            v |= ((c & 0x7f) as u64) << (7 * i);
            if c < 0x80 {
                return Ok(v);
            }
        }
        Err(DecodeError::new("varint overflows 64 bits"))
    }

    /// Reads a field tag. It refuses field number 0, numbers above
    /// [MAX_FIELD] and wire types 6 and 7.
    pub fn tag(&mut self) -> Result<(u32, u8), DecodeError> {
        let t = self.varint()?;
        let num = t >> 3;
        let wt = (t & 7) as u8;
        if num == 0 || num > MAX_FIELD {
            return Err(DecodeError::new(format!("invalid field number {num}")));
        }
        if wt > FIXED32 {
            return Err(DecodeError::new(format!("invalid wire type {wt}")));
        }
        Ok((num as u32, wt))
    }

    pub fn take(&mut self, n: usize) -> Result<&'a [u8], DecodeError> {
        if self.buf.len() - self.pos < n {
            return Err(DecodeError::new("truncated field"));
        }
        let s = &self.buf[self.pos..self.pos + n];
        self.pos += n;
        Ok(s)
    }

    /// Reads the length and the bytes of a length-delimited field.
    pub fn bytes(&mut self) -> Result<&'a [u8], DecodeError> {
        let n = self.varint()?;
        if n > (self.buf.len() - self.pos) as u64 {
            return Err(DecodeError::new("truncated field: the length is past the end"));
        }
        self.take(n as usize)
    }

    pub fn fixed32(&mut self) -> Result<u32, DecodeError> {
        let s = self.take(4)?;
        Ok(u32::from_le_bytes(s.try_into().unwrap()))
    }

    pub fn fixed64(&mut self) -> Result<u64, DecodeError> {
        let s = self.take(8)?;
        Ok(u64::from_le_bytes(s.try_into().unwrap()))
    }

    /// Skips the value of a field with number num and wire type wt. A group
    /// is skipped to its matching end. A stray end of group is an error.
    pub fn skip(&mut self, num: u32, wt: u8, depth: usize) -> Result<(), DecodeError> {
        match wt {
            VARINT => {
                self.varint()?;
            }
            FIXED64 => {
                self.take(8)?;
            }
            BYTES => {
                self.bytes()?;
            }
            FIXED32 => {
                self.take(4)?;
            }
            START_GROUP => {
                if depth >= MAX_DEPTH {
                    return Err(DecodeError::new("groups nest too deep"));
                }
                loop {
                    if self.done() {
                        return Err(DecodeError::new("truncated group"));
                    }
                    let (n, t) = self.tag()?;
                    if t == END_GROUP {
                        if n != num {
                            return Err(DecodeError::new("mismatched end of group"));
                        }
                        return Ok(());
                    }
                    self.skip(n, t, depth + 1)?;
                }
            }
            END_GROUP => return Err(DecodeError::new("end of group with no start")),
            _ => return Err(DecodeError::new(format!("invalid wire type {wt}"))),
        }
        Ok(())
    }
}

/// A TRP message: one message of trp/proto/tuios.proto.
pub trait Message: Default + Clone + fmt::Debug + PartialEq + Send + Sync + 'static {
    /// The name of the message in the schema.
    const NAME: &'static str;
    /// The frame type whose body is this message, if any.
    const FRAME_TYPE: Option<u64>;

    /// Appends the canonical bytes of the message.
    fn encode_to(&self, b: &mut Vec<u8>);

    /// Merges one field. Returns false for a field the message does not know,
    /// or a known field with another wire type: the caller skips it.
    fn merge_field(&mut self, num: u32, wt: u8, r: &mut Reader<'_>, depth: usize) -> Result<bool, DecodeError>;

    /// The message in the proto3 JSON mapping, with the field names of the
    /// schema. Fields with their default value are left out.
    fn to_json(&self) -> Value;

    /// Builds the message from its proto3 JSON value.
    fn from_json(v: &Value) -> Result<Self, String>;

    /// Checks the length limits that the comments of the schema give.
    fn check_limits(&self) -> Result<(), DecodeError>;

    /// The canonical bytes of the message.
    fn encode(&self) -> Vec<u8> {
        let mut b = Vec::new();
        self.encode_to(&mut b);
        b
    }

    /// Decodes data. It refuses malformed bytes and strings that are not
    /// UTF-8. It does not check the length limits: see [Message::check_limits].
    fn decode(data: &[u8]) -> Result<Self, DecodeError> {
        let mut m = Self::default();
        m.merge(data, 0)?;
        Ok(m)
    }

    /// Merges data into the message, as protobuf does for a field given twice.
    fn merge(&mut self, data: &[u8], depth: usize) -> Result<(), DecodeError> {
        if depth > MAX_DEPTH {
            return Err(DecodeError::new("messages nest too deep"));
        }
        let mut r = Reader::new(data);
        while !r.done() {
            let (num, wt) = r.tag()?;
            if !self.merge_field(num, wt, &mut r, depth)? {
                r.skip(num, wt, depth)?;
            }
        }
        Ok(())
    }
}

/// Code that runs for one message type, chosen by its schema name with
/// [crate::messages::with_message].
pub trait Visitor {
    type Out;
    fn visit<M: Message>(self) -> Self::Out;
}

/// Encodes a set message field, even when the message is empty.
pub fn put_message<M: Message>(b: &mut Vec<u8>, num: u32, m: &M) {
    let mut sub = Vec::new();
    m.encode_to(&mut sub);
    put_bytes_field(b, num, &sub);
}

/// Decodes one element of a repeated message field.
pub fn get_message<M: Message>(r: &mut Reader<'_>, depth: usize) -> Result<M, DecodeError> {
    let raw = r.bytes()?;
    let mut m = M::default();
    m.merge(raw, depth + 1)?;
    Ok(m)
}

/// Merges a message field into the message it already holds.
pub fn merge_message<M: Message>(r: &mut Reader<'_>, slot: &mut Option<M>, depth: usize) -> Result<(), DecodeError> {
    let raw = r.bytes()?;
    slot.get_or_insert_with(M::default).merge(raw, depth + 1)
}

/// The codec of one scalar kind of the schema.
pub trait Kind {
    type T: Clone + Default + PartialEq;
    const WT: u8;
    fn put(b: &mut Vec<u8>, v: &Self::T);
    fn get(r: &mut Reader<'_>) -> Result<Self::T, DecodeError>;
    fn is_default(v: &Self::T) -> bool {
        *v == Self::T::default()
    }
    fn to_json(v: &Self::T) -> Value;
    fn from_json(v: &Value) -> Result<Self::T, String>;
}

/// Appends a singular scalar field, unless it holds its default value.
pub fn put<K: Kind>(b: &mut Vec<u8>, num: u32, v: &K::T) {
    if K::is_default(v) {
        return;
    }
    put_tag(b, num, K::WT);
    K::put(b, v);
}

/// Appends a repeated scalar field. Numbers are packed, strings and bytes
/// are one field each.
pub fn put_repeated<K: Kind>(b: &mut Vec<u8>, num: u32, vs: &[K::T]) {
    if vs.is_empty() {
        return;
    }
    if K::WT == BYTES {
        for v in vs {
            put_tag(b, num, BYTES);
            K::put(b, v);
        }
        return;
    }
    let mut packed = Vec::new();
    for v in vs {
        K::put(&mut packed, v);
    }
    put_bytes_field(b, num, &packed);
}

/// Reads the elements of a packed repeated scalar field.
pub fn get_packed<K: Kind>(r: &mut Reader<'_>, out: &mut Vec<K::T>) -> Result<(), DecodeError> {
    let raw = r.bytes()?;
    let mut sub = Reader::new(raw);
    while !sub.done() {
        out.push(K::get(&mut sub)?);
    }
    Ok(())
}

fn json_int(v: &Value, lo: i128, hi: i128) -> Result<i128, String> {
    let n: i128 = match v {
        Value::Number(n) => {
            if let Some(i) = n.as_i64() {
                i as i128
            } else if let Some(u) = n.as_u64() {
                u as i128
            } else {
                let f = n.as_f64().unwrap_or(f64::NAN);
                if f.fract() != 0.0 || !f.is_finite() {
                    return Err(format!("{v} is not an integer"));
                }
                f as i128
            }
        }
        Value::String(s) => {
            if s.is_empty() || s.trim() != s {
                return Err(format!("{s:?} is not a number"));
            }
            match s.parse::<i128>() {
                Ok(n) => n,
                Err(_) => {
                    let f: f64 = s.parse().map_err(|_| format!("{s:?} is not a number"))?;
                    if f.fract() != 0.0 || !f.is_finite() {
                        return Err(format!("{s:?} is not an integer"));
                    }
                    f as i128
                }
            }
        }
        _ => return Err(format!("{v} is not a number")),
    };
    if n < lo || n > hi {
        return Err(format!("{n} is out of range"));
    }
    Ok(n)
}

fn json_float(v: &Value) -> Result<f64, String> {
    match v {
        Value::Number(n) => n.as_f64().ok_or_else(|| format!("{v} is not a number")),
        Value::String(s) => match s.as_str() {
            "NaN" => Ok(f64::NAN),
            "Infinity" => Ok(f64::INFINITY),
            "-Infinity" => Ok(f64::NEG_INFINITY),
            _ => s.parse().map_err(|_| format!("{s:?} is not a number")),
        },
        _ => Err(format!("{v} is not a number")),
    }
}

fn float_json(f: f64) -> Value {
    if f.is_nan() {
        Value::from("NaN")
    } else if f.is_infinite() {
        Value::from(if f > 0.0 { "Infinity" } else { "-Infinity" })
    } else {
        Value::from(f)
    }
}

/// The scalar kinds of protobuf.
pub mod kinds {
    use super::*;
    use base64::Engine;

    macro_rules! varint_kind {
        ($name:ident, $t:ty, $lo:expr, $hi:expr, $enc:expr, $dec:expr, $json:expr) => {
            pub struct $name;
            impl Kind for $name {
                type T = $t;
                const WT: u8 = VARINT;
                fn put(b: &mut Vec<u8>, v: &$t) {
                    let f: fn($t) -> u64 = $enc;
                    put_varint(b, f(*v));
                }
                fn get(r: &mut Reader<'_>) -> Result<$t, DecodeError> {
                    let f: fn(u64) -> $t = $dec;
                    Ok(f(r.varint()?))
                }
                fn to_json(v: &$t) -> Value {
                    let f: fn($t) -> Value = $json;
                    f(*v)
                }
                fn from_json(v: &Value) -> Result<$t, String> {
                    Ok(json_int(v, $lo, $hi)? as $t)
                }
            }
        };
    }

    varint_kind!(Uint64, u64, 0, u64::MAX as i128, |v| v, |v| v, |v| Value::from(v.to_string()));
    varint_kind!(Int64, i64, i64::MIN as i128, i64::MAX as i128, |v| v as u64, |v| v as i64, |v| {
        Value::from(v.to_string())
    });
    varint_kind!(Uint32, u32, 0, u32::MAX as i128, |v| v as u64, |v| v as u32, Value::from);
    varint_kind!(
        Int32,
        i32,
        i32::MIN as i128,
        i32::MAX as i128,
        |v| v as i64 as u64,
        |v| v as i32,
        Value::from
    );
    varint_kind!(
        Sint32,
        i32,
        i32::MIN as i128,
        i32::MAX as i128,
        |v| ((v << 1) ^ (v >> 31)) as u32 as u64,
        |v| {
            let u = v as u32;
            ((u >> 1) as i32) ^ -((u & 1) as i32)
        },
        Value::from
    );
    varint_kind!(
        Sint64,
        i64,
        i64::MIN as i128,
        i64::MAX as i128,
        |v| ((v << 1) ^ (v >> 63)) as u64,
        |v| ((v >> 1) as i64) ^ -((v & 1) as i64),
        |v| Value::from(v.to_string())
    );

    pub struct Bool;
    impl Kind for Bool {
        type T = bool;
        const WT: u8 = VARINT;
        fn put(b: &mut Vec<u8>, v: &bool) {
            put_varint(b, *v as u64);
        }
        fn get(r: &mut Reader<'_>) -> Result<bool, DecodeError> {
            Ok(r.varint()? != 0)
        }
        fn to_json(v: &bool) -> Value {
            Value::from(*v)
        }
        fn from_json(v: &Value) -> Result<bool, String> {
            v.as_bool().ok_or_else(|| format!("{v} is not true or false"))
        }
    }

    macro_rules! fixed_kind {
        ($name:ident, $t:ty, $wt:expr, $n:expr, $json:expr, $from:expr) => {
            pub struct $name;
            impl Kind for $name {
                type T = $t;
                const WT: u8 = $wt;
                fn put(b: &mut Vec<u8>, v: &$t) {
                    b.extend_from_slice(&v.to_le_bytes());
                }
                fn get(r: &mut Reader<'_>) -> Result<$t, DecodeError> {
                    Ok(<$t>::from_le_bytes(r.take($n)?.try_into().unwrap()))
                }
                fn is_default(v: &$t) -> bool {
                    v.to_le_bytes() == [0u8; $n]
                }
                fn to_json(v: &$t) -> Value {
                    let f: fn($t) -> Value = $json;
                    f(*v)
                }
                fn from_json(v: &Value) -> Result<$t, String> {
                    let f: fn(&Value) -> Result<$t, String> = $from;
                    f(v)
                }
            }
        };
    }

    fixed_kind!(Fixed32, u32, FIXED32, 4, Value::from, |v| Ok(
        json_int(v, 0, u32::MAX as i128)? as u32
    ));
    fixed_kind!(Sfixed32, i32, FIXED32, 4, Value::from, |v| Ok(
        json_int(v, i32::MIN as i128, i32::MAX as i128)? as i32
    ));
    fixed_kind!(Fixed64, u64, FIXED64, 8, |v| Value::from(v.to_string()), |v| Ok(
        json_int(v, 0, u64::MAX as i128)? as u64
    ));
    fixed_kind!(Sfixed64, i64, FIXED64, 8, |v| Value::from(v.to_string()), |v| Ok(
        json_int(v, i64::MIN as i128, i64::MAX as i128)? as i64
    ));
    fixed_kind!(Float, f32, FIXED32, 4, |v| float_json(v as f64), |v| Ok(json_float(v)? as f32));
    fixed_kind!(Double, f64, FIXED64, 8, float_json, json_float);

    pub struct Str;
    impl Kind for Str {
        type T = String;
        const WT: u8 = BYTES;
        fn put(b: &mut Vec<u8>, v: &String) {
            put_varint(b, v.len() as u64);
            b.extend_from_slice(v.as_bytes());
        }
        fn get(r: &mut Reader<'_>) -> Result<String, DecodeError> {
            let raw = r.bytes()?;
            String::from_utf8(raw.to_vec()).map_err(|_| DecodeError::new("a string field holds invalid UTF-8"))
        }
        fn to_json(v: &String) -> Value {
            Value::from(v.as_str())
        }
        fn from_json(v: &Value) -> Result<String, String> {
            v.as_str().map(str::to_owned).ok_or_else(|| format!("{v} is not a string"))
        }
    }

    pub struct Bytes;
    impl Kind for Bytes {
        type T = Vec<u8>;
        const WT: u8 = BYTES;
        fn put(b: &mut Vec<u8>, v: &Vec<u8>) {
            put_varint(b, v.len() as u64);
            b.extend_from_slice(v);
        }
        fn get(r: &mut Reader<'_>) -> Result<Vec<u8>, DecodeError> {
            Ok(r.bytes()?.to_vec())
        }
        fn to_json(v: &Vec<u8>) -> Value {
            Value::from(base64::engine::general_purpose::STANDARD.encode(v))
        }
        fn from_json(v: &Value) -> Result<Vec<u8>, String> {
            let s = v.as_str().ok_or_else(|| format!("{v} is not base64 text"))?;
            let s: String = s
                .trim_end_matches('=')
                .chars()
                .map(|c| match c {
                    '-' => '+',
                    '_' => '/',
                    c => c,
                })
                .collect();
            base64::engine::general_purpose::STANDARD_NO_PAD
                .decode(s)
                .map_err(|e| format!("bad base64: {e}"))
        }
    }

    /// An enum value. A value the schema does not name is kept as its number.
    pub fn enum_to_json(v: i32, names: &[(&str, i32)]) -> Value {
        for (n, x) in names {
            if *x == v {
                return Value::from(*n);
            }
        }
        Value::from(v)
    }

    pub fn enum_from_json(v: &Value, names: &[(&str, i32)]) -> Result<i32, String> {
        if let Some(s) = v.as_str() {
            for (n, x) in names {
                if *n == s {
                    return Ok(*x);
                }
            }
            return Err(format!("{s:?} is not a value of the enum"));
        }
        Int32::from_json(v)
    }
}

/// Reads a JSON object for a message: it maps each key, by its schema name
/// or its lowerCamelCase JSON name, to the schema name, and refuses unknown
/// and repeated keys. A null value is left out.
pub fn json_fields<'a>(name: &str, v: &'a Value, fields: &[&str]) -> Result<Vec<(usize, &'a Value)>, String> {
    let obj = v.as_object().ok_or_else(|| format!("{name}: want an object"))?;
    let mut out: Vec<(usize, &Value)> = Vec::new();
    for (key, val) in obj {
        let i = fields
            .iter()
            .position(|f| f == key || json_name(f) == *key)
            .ok_or_else(|| format!("{name}: unknown field {key:?}"))?;
        if out.iter().any(|(j, _)| *j == i) {
            return Err(format!("{name}: field {} given twice", fields[i]));
        }
        if !val.is_null() {
            out.push((i, val));
        }
    }
    Ok(out)
}

/// The lowerCamelCase JSON name of a schema field name.
pub fn json_name(name: &str) -> String {
    let mut out = String::with_capacity(name.len());
    let mut up = false;
    for c in name.chars() {
        if c == '_' {
            up = true;
        } else if up {
            out.extend(c.to_uppercase());
            up = false;
        } else {
            out.push(c);
        }
    }
    out
}

/// Reads a JSON list.
pub fn json_list<'a>(field: &str, v: &'a Value) -> Result<&'a Vec<Value>, String> {
    v.as_array().ok_or_else(|| format!("{field}: want a list"))
}

/// Refuses a field longer than its limit.
pub fn limit(msg: &str, field: &str, len: usize, max: usize) -> Result<(), DecodeError> {
    if len > max {
        return Err(DecodeError::new(format!("{msg}.{field} is {len} long, over its limit of {max}")));
    }
    Ok(())
}
