//! Welcome.node against the pin (section 5.2 of the spec).

use tuios_trp::{check_node, Error, Pin};

// The public key of RFC 8032 section 7.1, test 1, and the pin that
// tuios.dev/trp/transport gives for that node id.
const NODE: [u8; 32] = [
    0xd7, 0x5a, 0x98, 0x01, 0x82, 0xb1, 0x0a, 0xb7, 0xd5, 0x4b, 0xfe, 0xd3, 0xc9, 0x64, 0x07, 0x3a, 0x0e, 0xe1, 0x72, 0xf3, 0xda, 0xa6,
    0x23, 0x25, 0xaf, 0x02, 0x1a, 0x68, 0xf7, 0x07, 0x51, 0x1a,
];
const PIN: &str = "SHA256:BuP9j9opu2CrWVV95h7bCuzbIxE0vjDnW0Vfjht5L6k";

fn pin() -> Pin {
    PIN.parse().unwrap()
}

#[test]
fn a_node_id_that_gives_the_pin_is_kept() {
    assert_eq!(Pin::of_node(&NODE), pin());
    assert_eq!(check_node(&NODE, &pin()).unwrap(), NODE.to_vec());
}

#[test]
fn an_empty_node_id_is_taken_as_none() {
    assert!(check_node(&[], &pin()).unwrap().is_empty());
}

#[test]
fn a_node_id_that_gives_another_pin_is_refused() {
    let mut other = pin();
    other.0[0] ^= 1;
    assert!(matches!(check_node(&NODE, &other), Err(Error::PinMismatch(_))));
}

#[test]
fn a_node_id_that_is_not_32_bytes_is_refused() {
    assert!(matches!(check_node(&NODE[..31], &pin()), Err(Error::Protocol(_))));
}
