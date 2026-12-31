package input

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/app"
)

func TestFilesGoToTakesPaste(t *testing.T) {
	o := &app.OS{}
	o.OpenFilesView()
	o.FilesStartPrompt(true)
	if _, taken := pasteTakenByOverlay(o, "/work"); !taken {
		t.Fatal("The prompt missed a paste.")
	}
	if o.FilesPromptSubmit() == nil {
		t.Fatal("The destination stayed empty.")
	}
}
