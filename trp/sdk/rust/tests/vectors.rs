//! Runs every vector of trp/testdata/vectors through the adapter of the SDK,
//! as trp/cmd/trpconform does, so cargo test checks the codec without Go.

use std::path::Path;

use serde_json::{json, Value};
use tuios_trp::conform::answer;

fn same_json(name: &str, got: &Value, want: &Value) -> Result<(), String> {
    // Both sides go through the codec: a value is right when it encodes to
    // the bytes the vector value encodes to.
    let enc = |v: &Value| answer(&json!({ "op": "encode", "message": name, "value": v })).map(|r| r["hex"].clone());
    let (g, w) = (enc(got)?, enc(want)?);
    if g != w {
        return Err(format!("decoded {got}, want {want}"));
    }
    Ok(())
}

#[test]
fn every_vector_passes() {
    let dir = Path::new(env!("CARGO_MANIFEST_DIR")).join("../../testdata/vectors");
    let index: Value = serde_json::from_str(&std::fs::read_to_string(dir.join("index.json")).unwrap()).unwrap();
    let mut failed = Vec::new();
    let mut checks = 0;
    for f in index["files"].as_array().unwrap() {
        let path = dir.join(f.as_str().unwrap());
        let v: Value = serde_json::from_str(&std::fs::read_to_string(&path).unwrap()).unwrap();
        let kind = v["kind"].as_str().unwrap();
        let msg = v["message"].as_str().unwrap_or("");
        let input = v["input_hex"].as_str().unwrap();
        let name = format!("{kind}/{}", v["name"].as_str().unwrap());
        let mut check = |op: &str, res: Result<(), String>| {
            checks += 1;
            if let Err(e) = res {
                failed.push(format!("{name} {op}: {e}"));
            }
        };
        match kind {
            "message" | "decode" => {
                let want = v["canonical_hex"].as_str().unwrap_or("");
                let rt = answer(&json!({ "op": "roundtrip", "message": msg, "hex": input }));
                check(
                    "roundtrip",
                    rt.and_then(|r| {
                        if r["hex"] == want {
                            Ok(())
                        } else {
                            Err(format!("encoded {}, want {want}", r["hex"]))
                        }
                    }),
                );
                let dec = answer(&json!({ "op": "decode", "message": msg, "hex": input }));
                check("decode", dec.and_then(|r| same_json(msg, &r["value"], &v["value"])));
                if kind == "message" {
                    let enc = answer(&json!({ "op": "encode", "message": msg, "value": v["value"] }));
                    check(
                        "encode",
                        enc.and_then(|r| {
                            if r["hex"] == want {
                                Ok(())
                            } else {
                                Err(format!("encoded {}, want {want}", r["hex"]))
                            }
                        }),
                    );
                }
            }
            "reject" => {
                let rt = answer(&json!({ "op": "roundtrip", "message": msg, "hex": input }));
                check(
                    "roundtrip",
                    if rt.is_err() {
                        Ok(())
                    } else {
                        Err("accepted malformed bytes".into())
                    },
                );
            }
            "frames" => {
                let fr = answer(&json!({ "op": "frames", "hex": input }));
                let res = match (v.get("error"), fr) {
                    (Some(_), Ok(_)) => Err("accepted a malformed stream".into()),
                    (Some(_), Err(_)) => Ok(()),
                    (None, Err(e)) => Err(format!("refused a valid stream: {e}")),
                    (None, Ok(r)) => {
                        if r["frames"] == v["frames"] {
                            Ok(())
                        } else {
                            Err(format!("frames {}, want {}", r["frames"], v["frames"]))
                        }
                    }
                };
                check("frames", res);
            }
            k => panic!("unknown kind {k}"),
        }
    }
    assert!(
        failed.is_empty(),
        "{} of {checks} checks failed:\n{}",
        failed.len(),
        failed.join("\n")
    );
    assert!(checks > 400, "only {checks} checks ran");
}
