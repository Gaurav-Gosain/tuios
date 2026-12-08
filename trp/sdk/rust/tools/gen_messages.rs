//! Generates src/messages.rs from trp/proto/tuios.proto.
//!
//! The parser reads the subset of proto3 that trp/cmd/trpgen accepts: enums,
//! messages, scalar, string, bytes, enum and message fields, and repeated
//! fields. It also reads the length limits in the field comments, such as
//! "At most 1024 bytes", for Message::check_limits.
//!
//! tests/generated.rs runs it and fails when src/messages.rs is out of date.
//! Run TRP_REGEN=1 cargo test --test generated after a change to the schema.

use std::collections::BTreeMap;
use std::fmt::Write;

const SCALARS: &[(&str, &str, &str)] = &[
    // schema type, kind, Rust type
    ("double", "Double", "f64"),
    ("float", "Float", "f32"),
    ("int32", "Int32", "i32"),
    ("int64", "Int64", "i64"),
    ("uint32", "Uint32", "u32"),
    ("uint64", "Uint64", "u64"),
    ("sint32", "Sint32", "i32"),
    ("sint64", "Sint64", "i64"),
    ("fixed32", "Fixed32", "u32"),
    ("fixed64", "Fixed64", "u64"),
    ("sfixed32", "Sfixed32", "i32"),
    ("sfixed64", "Sfixed64", "i64"),
    ("bool", "Bool", "bool"),
    ("string", "Str", "String"),
    ("bytes", "Bytes", "Vec<u8>"),
];

const KEYWORDS: &[&str] = &[
    "as", "break", "const", "continue", "else", "enum", "extern", "false", "fn", "for", "if", "impl", "in", "let", "loop", "match", "mod",
    "move", "mut", "pub", "ref", "return", "static", "struct", "trait", "true", "type", "unsafe", "use", "where", "while", "async",
    "await", "dyn", "abstract", "become", "box", "do", "final", "macro", "override", "priv", "typeof", "unsized", "virtual", "yield",
    "try", "gen",
];

struct Field {
    num: u32,
    name: String,
    ty: String,
    repeated: bool,
    /// The most bytes, or the most entries of a repeated field.
    limit: Option<usize>,
}

struct Schema {
    enums: Vec<(String, Vec<(String, i64)>)>,
    messages: Vec<(String, Vec<Field>)>,
}

fn parse_limit(comment: &str) -> Option<usize> {
    let words: Vec<&str> = comment.split_whitespace().collect();
    for i in 0..words.len().saturating_sub(3) {
        if words[i] == "At" && words[i + 1] == "most" {
            let n: usize = words[i + 2].parse().ok()?;
            let unit = words[i + 3].trim_end_matches(['.', ',', ';']);
            return match unit {
                "bytes" | "entries" => Some(n),
                "KiB" => Some(n << 10),
                "MiB" => Some(n << 20),
                _ => None,
            };
        }
    }
    None
}

fn parse(text: &str) -> Result<Schema, String> {
    let mut enums = Vec::new();
    let mut messages: Vec<(String, Vec<Field>)> = Vec::new();
    let mut block: Option<(bool, String)> = None; // (is_enum, name)
    let mut enum_vals: Vec<(String, i64)> = Vec::new();
    let mut fields: Vec<Field> = Vec::new();
    let mut comment = String::new();
    for raw in text.lines() {
        let line = raw.trim();
        if let Some(c) = line.strip_prefix("//") {
            comment.push(' ');
            comment.push_str(c.trim());
            continue;
        }
        let code = match line.find("//") {
            Some(i) => line[..i].trim(),
            None => line,
        };
        if code.is_empty() {
            comment.clear();
            continue;
        }
        if let Some((is_enum, name)) = &block {
            if code == "}" {
                if *is_enum {
                    enums.push((name.clone(), std::mem::take(&mut enum_vals)));
                } else {
                    let mut fs = std::mem::take(&mut fields);
                    fs.sort_by_key(|f| f.num);
                    messages.push((name.clone(), fs));
                }
                block = None;
                comment.clear();
                continue;
            }
            let stmt = code.strip_suffix(';').ok_or_else(|| format!("{name}: cannot read {code:?}"))?;
            let (lhs, num) = stmt.split_once('=').ok_or_else(|| format!("{name}: cannot read {code:?}"))?;
            let num = num.trim();
            let toks: Vec<&str> = lhs.split_whitespace().collect();
            if *is_enum {
                if toks.len() != 1 {
                    return Err(format!("{name}: cannot read {code:?}"));
                }
                enum_vals.push((toks[0].to_string(), num.parse().map_err(|_| format!("{name}: bad value {num}"))?));
            } else {
                let (repeated, ty, fname) = match toks.as_slice() {
                    ["repeated", t, n] => (true, *t, *n),
                    [t, n] => (false, *t, *n),
                    _ => return Err(format!("{name}: cannot read {code:?}")),
                };
                fields.push(Field {
                    num: num.parse().map_err(|_| format!("{name}: bad field number {num}"))?,
                    name: fname.to_string(),
                    ty: ty.to_string(),
                    repeated,
                    limit: parse_limit(&comment),
                });
            }
            comment.clear();
            continue;
        }
        let toks: Vec<&str> = code.split_whitespace().collect();
        match toks.as_slice() {
            ["enum", n, "{"] => block = Some((true, n.to_string())),
            ["message", n, "{"] => block = Some((false, n.to_string())),
            ["message", n, "{}"] => messages.push((n.to_string(), Vec::new())),
            [first, ..] if ["syntax", "package", "option"].contains(first) => {}
            _ => return Err(format!("cannot read {code:?}")),
        }
        comment.clear();
    }
    if let Some((_, n)) = block {
        return Err(format!("{n} has no closing brace"));
    }
    let names: Vec<&str> = messages
        .iter()
        .map(|(n, _)| n.as_str())
        .chain(enums.iter().map(|(n, _)| n.as_str()))
        .collect();
    for (m, fs) in &messages {
        for f in fs {
            if !SCALARS.iter().any(|s| s.0 == f.ty) && !names.contains(&f.ty.as_str()) {
                return Err(format!("{m}.{}: unknown type {}", f.name, f.ty));
            }
        }
    }
    Ok(Schema { enums, messages })
}

fn screaming(name: &str) -> String {
    let mut out = String::new();
    for (i, c) in name.chars().enumerate() {
        if c.is_uppercase() && i > 0 {
            out.push('_');
        }
        out.extend(c.to_uppercase());
    }
    out
}

fn camel(name: &str) -> String {
    name.split('_')
        .map(|p| {
            let p = p.to_lowercase();
            let mut c = p.chars();
            match c.next() {
                Some(f) => f.to_uppercase().collect::<String>() + c.as_str(),
                None => String::new(),
            }
        })
        .collect()
}

fn ident(name: &str) -> String {
    if KEYWORDS.contains(&name) {
        format!("r#{name}")
    } else if ["self", "super", "crate", "Self"].contains(&name) {
        format!("{name}_")
    } else {
        name.to_string()
    }
}

/// Generates the Rust source of the schema in proto.
pub fn generate(proto: &str) -> Result<String, String> {
    let s = parse(proto)?;
    let enum_names: Vec<&str> = s.enums.iter().map(|(n, _)| n.as_str()).collect();
    let mut frame_types: BTreeMap<String, i64> = BTreeMap::new();
    if let Some((_, vals)) = s.enums.iter().find(|(n, _)| n == "FrameType") {
        for (c, v) in vals {
            frame_types.insert(camel(c.trim_start_matches("FRAME_TYPE_")), *v);
        }
    }
    let mut o = String::new();
    o.push_str("//! The messages of trp/proto/tuios.proto. Generated by tools/gen_messages.rs. Do not edit.\n\n");
    o.push_str("#![allow(clippy::all)]\n\n");
    o.push_str("use serde_json::Value;\n\n");
    o.push_str("use crate::wire::{self, kinds, DecodeError, Kind, Message, Reader, Visitor};\n");
    for (name, vals) in &s.enums {
        let prefix = screaming(name) + "_";
        writeln!(
            o,
            "\n/// The values of the enum {name}.\n#[derive(Clone, Copy, Debug)]\npub struct {name};\n\nimpl {name} {{"
        )
        .unwrap();
        for (c, v) in vals {
            writeln!(o, "    pub const {}: i32 = {v};", c.strip_prefix(&prefix).unwrap_or(c)).unwrap();
        }
        writeln!(o, "    /// The names of the values, as the proto3 JSON mapping writes them.").unwrap();
        write!(o, "    pub const NAMES: &'static [(&'static str, i32)] = &[").unwrap();
        for (c, v) in vals {
            write!(o, "(\"{c}\", {v}), ").unwrap();
        }
        o.push_str("];\n}\n");
    }
    for (mname, fields) in &s.messages {
        let kind_of = |f: &Field| -> (String, String) {
            if let Some(sc) = SCALARS.iter().find(|x| x.0 == f.ty) {
                (format!("kinds::{}", sc.1), sc.2.to_string())
            } else if enum_names.contains(&f.ty.as_str()) {
                ("kinds::Int32".to_string(), "i32".to_string())
            } else {
                (String::new(), f.ty.clone())
            }
        };
        let is_msg = |f: &Field| !SCALARS.iter().any(|x| x.0 == f.ty) && !enum_names.contains(&f.ty.as_str());
        let is_enum = |f: &Field| enum_names.contains(&f.ty.as_str());
        writeln!(
            o,
            "\n/// The message {mname} of the schema.\n#[derive(Clone, Debug, Default, PartialEq)]\npub struct {mname} {{"
        )
        .unwrap();
        for f in fields {
            let (_, rt) = kind_of(f);
            let t = if f.repeated {
                format!("Vec<{rt}>")
            } else if is_msg(f) {
                format!("Option<{rt}>")
            } else {
                rt
            };
            if is_enum(f) {
                writeln!(o, "    /// A value of {}.", f.ty).unwrap();
            }
            writeln!(o, "    pub {}: {t},", ident(&f.name)).unwrap();
        }
        o.push_str("}\n");
        let ft = match frame_types.get(mname) {
            Some(v) => format!("Some({v})"),
            None => "None".to_string(),
        };
        writeln!(
            o,
            "\nimpl Message for {mname} {{\n    const NAME: &'static str = \"{mname}\";\n    const FRAME_TYPE: Option<u64> = {ft};\n"
        )
        .unwrap();
        // encode
        writeln!(
            o,
            "    fn encode_to(&self, {}b: &mut Vec<u8>) {{",
            if fields.is_empty() { "_" } else { "" }
        )
        .unwrap();
        for f in fields {
            let id = ident(&f.name);
            let (k, _) = kind_of(f);
            let n = f.num;
            if is_msg(f) && f.repeated {
                writeln!(
                    o,
                    "        for m in &self.{id} {{\n            wire::put_message(b, {n}, m);\n        }}"
                )
                .unwrap();
            } else if is_msg(f) {
                writeln!(
                    o,
                    "        if let Some(m) = &self.{id} {{\n            wire::put_message(b, {n}, m);\n        }}"
                )
                .unwrap();
            } else if f.repeated {
                writeln!(o, "        wire::put_repeated::<{k}>(b, {n}, &self.{id});").unwrap();
            } else {
                writeln!(o, "        wire::put::<{k}>(b, {n}, &self.{id});").unwrap();
            }
        }
        o.push_str("    }\n\n");
        // merge_field
        let u = if fields.is_empty() { "_" } else { "" };
        writeln!(
            o,
            "    fn merge_field(&mut self, {u}num: u32, {u}wt: u8, {u}r: &mut Reader<'_>, {u}depth: usize) -> Result<bool, DecodeError> {{"
        )
        .unwrap();
        if fields.is_empty() {
            o.push_str("        Ok(false)\n    }\n\n");
        } else {
            o.push_str("        let _ = depth;\n        match (num, wt) {\n");
            for f in fields {
                let id = ident(&f.name);
                let (k, _) = kind_of(f);
                let n = f.num;
                if is_msg(f) && f.repeated {
                    writeln!(o, "            ({n}, wire::BYTES) => self.{id}.push(wire::get_message(r, depth)?),").unwrap();
                } else if is_msg(f) {
                    writeln!(
                        o,
                        "            ({n}, wire::BYTES) => wire::merge_message(r, &mut self.{id}, depth)?,"
                    )
                    .unwrap();
                } else if f.repeated {
                    writeln!(
                        o,
                        "            ({n}, wt) if wt == <{k} as Kind>::WT => self.{id}.push(<{k} as Kind>::get(r)?),"
                    )
                    .unwrap();
                    writeln!(o, "            ({n}, wire::BYTES) => wire::get_packed::<{k}>(r, &mut self.{id})?,").unwrap();
                } else {
                    writeln!(
                        o,
                        "            ({n}, wt) if wt == <{k} as Kind>::WT => self.{id} = <{k} as Kind>::get(r)?,"
                    )
                    .unwrap();
                }
            }
            o.push_str("            _ => return Ok(false),\n        }\n        Ok(true)\n    }\n\n");
        }
        // to_json
        writeln!(o, "    fn to_json(&self) -> Value {{").unwrap();
        writeln!(
            o,
            "        let {}out = serde_json::Map::new();",
            if fields.is_empty() { "" } else { "mut " }
        )
        .unwrap();
        for f in fields {
            let id = ident(&f.name);
            let (k, _) = kind_of(f);
            let nm = &f.name;
            let conv = |x: &str| -> String {
                if is_msg(f) {
                    format!("{x}.to_json()")
                } else if is_enum(f) {
                    format!("kinds::enum_to_json(*{x}, {}::NAMES)", f.ty)
                } else {
                    format!("<{k} as Kind>::to_json({x})")
                }
            };
            if f.repeated {
                writeln!(o, "        if !self.{id}.is_empty() {{\n            out.insert(\"{nm}\".into(), Value::Array(self.{id}.iter().map(|x| {}).collect()));\n        }}", conv("x")).unwrap();
            } else if is_msg(f) {
                writeln!(
                    o,
                    "        if let Some(m) = &self.{id} {{\n            out.insert(\"{nm}\".into(), m.to_json());\n        }}"
                )
                .unwrap();
            } else {
                writeln!(
                    o,
                    "        if !<{k} as Kind>::is_default(&self.{id}) {{\n            out.insert(\"{nm}\".into(), {});\n        }}",
                    conv(&format!("&self.{id}"))
                )
                .unwrap();
            }
        }
        o.push_str("        Value::Object(out)\n    }\n\n");
        // from_json
        let names: Vec<String> = fields.iter().map(|f| format!("\"{}\"", f.name)).collect();
        writeln!(o, "    fn from_json(v: &Value) -> Result<Self, String> {{").unwrap();
        writeln!(o, "        let {}m = Self::default();", if fields.is_empty() { "" } else { "mut " }).unwrap();
        writeln!(
            o,
            "        for (i, {}x) in wire::json_fields(\"{mname}\", v, &[{}])? {{",
            if fields.is_empty() { "_" } else { "" },
            names.join(", ")
        )
        .unwrap();
        o.push_str("            match i {\n");
        for (i, f) in fields.iter().enumerate() {
            let id = ident(&f.name);
            let (k, _) = kind_of(f);
            let one = |x: &str| -> String {
                if is_msg(f) {
                    format!("{}::from_json({x})", f.ty)
                } else if is_enum(f) {
                    format!("kinds::enum_from_json({x}, {}::NAMES)", f.ty)
                } else {
                    format!("<{k} as Kind>::from_json({x})")
                }
            };
            let nm = &f.name;
            if f.repeated {
                writeln!(o, "                {i} => {{\n                    for e in wire::json_list(\"{nm}\", x)? {{\n                        m.{id}.push({}.map_err(|e| format!(\"{mname}.{nm}: {{e}}\"))?);\n                    }}\n                }}", one("e")).unwrap();
            } else if is_msg(f) {
                writeln!(o, "                {i} => m.{id} = Some({}?),", one("x")).unwrap();
            } else {
                writeln!(
                    o,
                    "                {i} => m.{id} = {}.map_err(|e| format!(\"{mname}.{nm}: {{e}}\"))?,",
                    one("x")
                )
                .unwrap();
            }
        }
        o.push_str("                _ => unreachable!(),\n            }\n        }\n        Ok(m)\n    }\n\n");
        // check_limits
        writeln!(o, "    fn check_limits(&self) -> Result<(), DecodeError> {{").unwrap();
        for f in fields {
            let id = ident(&f.name);
            if let Some(max) = f.limit {
                writeln!(o, "        wire::limit(\"{mname}\", \"{}\", self.{id}.len(), {max})?;", f.name).unwrap();
            }
            if is_msg(f) && f.repeated {
                writeln!(o, "        for m in &self.{id} {{\n            m.check_limits()?;\n        }}").unwrap();
            } else if is_msg(f) {
                writeln!(
                    o,
                    "        if let Some(m) = &self.{id} {{\n            m.check_limits()?;\n        }}"
                )
                .unwrap();
            }
        }
        o.push_str("        Ok(())\n    }\n}\n");
    }
    // the registry used by the conformance adapter
    o.push_str("\n/// The names of every message of the schema.\npub const MESSAGE_NAMES: &[&str] = &[");
    for (m, _) in &s.messages {
        write!(o, "\"{m}\", ").unwrap();
    }
    o.push_str("];\n\n");
    o.push_str("/// Calls the visitor with the message type of the schema name name.\npub fn with_message<V: Visitor>(name: &str, v: V) -> Option<V::Out> {\n    match name {\n");
    for (m, _) in &s.messages {
        writeln!(o, "        \"{m}\" => Some(v.visit::<{m}>()),").unwrap();
    }
    o.push_str("        _ => None,\n    }\n}\n");
    Ok(o)
}
