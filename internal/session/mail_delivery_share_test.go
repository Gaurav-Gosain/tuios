package session

import (
	"fmt"
	"testing"
)

func TestBusyMachineKeepsTheReceiptsOfOthers(t *testing.T) {
	quiet := []deliveryKey{{Peer: "quiet", ID: "a"}, {Peer: "quiet", ID: "b"}}
	record := func(i int) deliveryRecord {
		key := deliveryKey{Peer: "busy", ID: fmt.Sprint(i)}
		if i < len(quiet) {
			key = quiet[i]
		}
		return deliveryRecord{deliveryKey: key, Message: uint64(i + 1)}
	}
	const sent = 2*deliveryHistory + 10
	all := make([]deliveryRecord, sent)
	var live []deliveryRecord
	for i := range all {
		all[i] = record(i)
		live = appendDeliveryRecord(live, all[i])
	}
	for name, got := range map[string][]deliveryRecord{"live": live, "restart": mergeDeliveryRecords(append([]deliveryRecord(nil), all...))} {
		if len(got) != deliveryHistory {
			t.Fatalf("%s: %d receipts, want %d", name, len(got), deliveryHistory)
		}
		for i, r := range got {
			want := all[sent-deliveryHistory+i]
			if i < len(quiet) {
				want = all[i]
			}
			if r != want {
				t.Fatalf("%s: receipt %d is %v, want %v", name, i, r.deliveryKey, want.deliveryKey)
			}
		}
	}
}

func TestMachinesShareTheReceipts(t *testing.T) {
	var list []deliveryRecord
	for i := range 3 * deliveryHistory {
		peer := "a"
		if i >= deliveryHistory {
			peer = "b"
		}
		list = appendDeliveryRecord(list, deliveryRecord{deliveryKey: deliveryKey{Peer: peer, ID: fmt.Sprint(i)}, Message: uint64(i + 1)})
	}
	n := map[string]int{}
	for _, r := range list {
		n[r.Peer]++
	}
	if n["a"] != deliveryHistory/2 || n["b"] != deliveryHistory/2 {
		t.Fatalf("receipts for each machine: %v, want equal shares", n)
	}
}
