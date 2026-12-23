package editor

import (
	"strings"
	"testing"

	"tuios.dev/tml"
	"tuios.dev/tml/edit"
)

const secretApp = `<tml id="tuios-app" version="1" title="Shop" state='{"cups":[{"Time":"9 am","Cups":587,"Buyer":"Mrs Fox"},{"Time":"10 am","Cups":863,"Buyer":"Mr Bear"},{"Time":"11 am","Cups":777,"Buyer":"Ann"}],"cups_time":"10:42","cups_at":1766400000,"cups_error":"","tips":4321,"out":"read /home/mia/log.txt","win":"C:\\Users\\mia"}'>
  <!-- my notes: /home/mia/secret.txt -->
  <col gap="1" pad="1 3">
    <card title="Cups today" role="error"><stat label="" value="{round(sum(state.cups, 'Cups'), 2)}" role="error"/></card>
    <card title="Money in" role="success"><stat label="" value="$9,876.50" role="success"/></card>
    <text>From ~/mia.csv and/or my friends</text>
    <card title="Tips"><stat label="" value="{state.tips}"/></card>
    <card title="Cups by hour" role="warning"><bar h="12" x="Time" y="Cups" role="warning" data="state.cups"/></card>
    <card title="Friends"><list items='[{"text":"Zoe"},{"text":"Yan"}]'><text>{item.text}</text></list></card>
    <image alt="Us" src="file:mia/beach.png"/>
    <row>
      <button on-press="run('state.out', 'rm -rf /data/mia'); say('Done')">Clean</button>
      <button on-press="refresh('state.cups')">Fresh</button>
      <button on-press="set('state.tips', state.tips + 1)">Tip</button>
    </row>
  </col>
  <data bind="state.cups" format="csv" every="1m" file="/home/mia/sales.csv"/>
</tml>`

func TestShareKeepsPrivateThingsHome(t *testing.T) {
	d, err := edit.Open([]byte(secretApp))
	if err != nil {
		t.Fatal(err)
	}
	for _, own := range []bool{false, true} {
		src, left, err := share(*d, own)
		if err != nil {
			t.Fatal(err)
		}
		valid(t, src)
		s := string(src)
		for _, secret := range []string{"/home/mia", "sales.csv", "secret", "beach", "rm -rf", "<data", "run(", "refresh(", "10:42", "1766400000", "mia.csv", "log.txt", "Users"} {
			if strings.Contains(s, secret) {
				t.Errorf("own %v: the copy has %q:\n%s", own, secret, s)
			}
		}
		for _, mine := range []string{"587", "9,876.50", "4321", "Mrs Fox", "Zoe"} {
			if strings.Contains(s, mine) != own {
				t.Errorf("own %v: the copy has %q: %v\n%s", own, mine, !own, s)
			}
		}
		if left != 2 || !strings.Contains(s, "say('Done')") || !strings.Contains(s, "9 am") || !strings.Contains(s, "From a file and/or my friends") {
			t.Errorf("own %v: %d parts left out:\n%s", own, left, s)
		}
	}
	if string(d.Source()) != secretApp {
		t.Error("the copy changed the app")
	}
}

const privateApp = `<tml id="tuios-app" version="1" title="Shop" state='{"owner_ssn":"123-45-6789","customer":"Jane Doe","about":{"boss":"Ann Lee"},"page":"home","secret_note":"payroll.pdf","cups":[{"day":"Mon","v":10,"role":"Manager Bob"}]}'>
  <col gap="1" pad="1 3">
    <text>See payroll.pdf and secrets.json and /secret_root and resume.docx, 5 /day</text>
    <text>{state.customer} {state.about.boss}</text>
    <text show="{state.page == 'home'}">Welcome</text>
    <bar h="6" x="day" y="v" data="state.cups"/>
  </col>
</tml>`

func TestShareShowsAllThatGoes(t *testing.T) {
	d, err := edit.Open([]byte(privateApp))
	if err != nil {
		t.Fatal(err)
	}
	for _, own := range []bool{false, true} {
		src, _, err := share(*d, own)
		if err != nil {
			t.Fatal(err)
		}
		valid(t, src)
		s := string(src)
		for _, secret := range []string{"123-45", "owner_ssn", "secret", "payroll", "resume"} {
			if strings.Contains(s, secret) {
				t.Errorf("own %v: the copy has %q:\n%s", own, secret, s)
			}
		}
		for _, mine := range []string{"Jane Doe", "Ann Lee", "Manager Bob"} {
			if strings.Contains(s, mine) != own {
				t.Errorf("own %v: %q in the copy: %v\n%s", own, mine, !own, s)
			}
		}
		if !strings.Contains(s, `"page": "home"`) || !strings.Contains(s, "5 /day") {
			t.Errorf("the copy lost its page:\n%s", s)
		}
		lines, err := insideOf(src)
		if err != nil {
			t.Fatal(err)
		}
		all := strings.Join(lines, "\n")
		for _, want := range []string{"Shop", "Welcome", "See a file and a file", "home"} {
			if !strings.Contains(all, want) {
				t.Errorf("own %v: the list has no %q:\n%s", own, want, all)
			}
		}
		if own && (!strings.Contains(all, "Jane Doe") || !strings.Contains(all, "Mon, 10, Manager Bob")) {
			t.Errorf("the list hides her words:\n%s", all)
		}
	}
}

const leakyApp = `<tml id="tuios-app" version="1" title="Sales from /home/alice/sales.csv ({state.n})" state='{"n":1,"info":{"Jane Doe":"secret-val","ok":2},"where":"C:\\\\Users\\\\Alice Smith\\\\tax, 2025\\\\q1"}'>
  <col gap="1" pad="1 3">
    <card title="From /home/alice/q4.csv ({state.n})"><stat label="" value="1"/></card>
    <text>Notes in /home/alice/my taxes/secret_ledger and C:\Users\Alice Smith\payroll.csv</text>
    <text>{state.info.ok} {state.where} {'~/alice/Mia\'s plans'} and 5 /day or yes/no at https://example.com/home/page</text>
    <text>Look:/Volumes/Alice Disk/a b. It is late</text>
    <text>My Best Sales.csv</text>
    <button on-press="say('See /home/alice/payroll.pdf and Co'); copy('file:///home/alice/x y/z')">Help</button>
  </col>
  <data bind="state.rows" format="csv" file="/srv/My Best Sales.csv"/>
</tml>`

func TestShareTakesOutEachPath(t *testing.T) {
	d, err := edit.Open([]byte(leakyApp))
	if err != nil {
		t.Fatal(err)
	}
	for _, own := range []bool{false, true} {
		src, _, err := share(*d, own)
		if err != nil {
			t.Fatal(err)
		}
		valid(t, src)
		s := string(src)
		for _, secret := range []string{"alice", "Alice", "ledger", "payroll", "taxes", "Smith", "2025", "Disk", "plans", "Best", "Users", "sales.csv", "q4"} {
			if strings.Contains(s, secret) {
				t.Errorf("own %v: the copy has %q:\n%s", own, secret, s)
			}
		}
		if strings.Contains(s, "Jane Doe") != own {
			t.Errorf("own %v: Jane Doe:\n%s", own, s)
		}
		for _, want := range []string{"Sales from a file", "5 /day or yes/no at https://example.com/home/page", "It is late", "say('See a file"} {
			if !strings.Contains(s, want) {
				t.Errorf("own %v: the copy lost %q:\n%s", own, want, s)
			}
		}
	}
	for _, bad := range []string{`<text><a href="https://example.com/?p=/home/alice/x">Go</a></text>`} {
		d, err := edit.Open([]byte(`<tml id="tuios-app" version="1" title="A"><col>` + bad + `</col></tml>`))
		if err != nil {
			t.Fatal(err)
		}
		if src, _, err := share(*d, true); err == nil || !strings.Contains(err.Error(), "/home/alice/x") {
			t.Errorf("the copy is written: %v\n%s", err, src)
		}
	}
}

func FuzzShare(f *testing.F) {
	f.Add([]byte(secretApp))
	f.Add([]byte(lostApp))
	f.Add([]byte(pressApp))
	for _, i := range ideas {
		if b, err := ideaFiles.ReadFile("ideas/" + i.file + ".tml"); err == nil {
			f.Add(b)
		}
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		d, err := edit.Open(src)
		if err != nil {
			return
		}
		for _, own := range []bool{false, true} {
			out, _, err := share(*d, own)
			if err != nil {
				continue
			}
			root, err := tml.Parse(out, nil)
			if err != nil {
				t.Fatal(err)
			}
			if at, _, _ := outsideOf(root); at != "" || tml.HasCommands(root) {
				t.Fatalf("the copy reads outside at %q:\n%s", at, out)
			}
		}
	})
}
