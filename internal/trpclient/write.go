package trpclient

import tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"

func (b *bridge) writePane(name string, data []byte) error {
	return tuiosession.WritePTYOutput(b.remote, name, data)
}

func (b *bridge) writeMessage(_ string, data []byte) error {
	_, err := b.remote.Write(data)
	return err
}
