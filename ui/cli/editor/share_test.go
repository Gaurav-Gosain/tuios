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
  <data bind="state.cups" format="csv" every="1m" cmd="cat -- '/home/mia/sales.csv'"/>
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
