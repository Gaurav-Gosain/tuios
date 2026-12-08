//! Checks that src/messages.rs is the output of the generator for the schema.
//! With TRP_REGEN=1 it writes the file.

#[path = "../tools/gen_messages.rs"]
mod gen_messages;

#[test]
fn messages_are_generated_from_the_schema() {
    let dir = std::path::Path::new(env!("CARGO_MANIFEST_DIR"));
    let proto = std::fs::read_to_string(dir.join("../../proto/tuios.proto")).expect("read the schema");
    let text = gen_messages::generate(&proto).expect("generate");
    let path = dir.join("src/messages.rs");
    if std::env::var_os("TRP_REGEN").is_some() {
        std::fs::write(&path, &text).expect("write src/messages.rs");
        return;
    }
    let have = std::fs::read_to_string(&path).unwrap_or_default();
    assert!(
        have == text,
        "src/messages.rs is out of date: run TRP_REGEN=1 cargo test --test generated"
    );
}
