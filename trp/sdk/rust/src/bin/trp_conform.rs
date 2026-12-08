//! The conformance adapter of the Rust SDK. See tuios_trp::conform.

use std::io::{BufRead, Write};

fn main() {
    let stdin = std::io::stdin();
    let mut out = std::io::stdout().lock();
    for line in stdin.lock().lines() {
        let Ok(line) = line else { break };
        if line.trim().is_empty() {
            continue;
        }
        let ans = tuios_trp::conform::serve_line(&line);
        if writeln!(out, "{ans}").and_then(|_| out.flush()).is_err() {
            break;
        }
    }
}
