//go:build unix

package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/fipni-app/fipni/internal/server"
)

// On a Mac, "fipni serve" waits for both of its addresses when they are in use, says so,
// and runs once they are free. Somebody who stops a Fipni of their own and installs the service right
// after would otherwise read "address already in use" with nothing there.
func TestServeWaitsForItsAddresses(t *testing.T) {
	was := server.HoldsAddresses
	server.HoldsAddresses = true
	defer func() { server.HoldsAddresses = was }()
	for lang, waiting := range map[string]string{"en": " is in use. A Mac also", "es": " está en uso. Un Mac también"} {
		in := newInstall(t)
		if err := in.store.Close(); err != nil {
			t.Fatal(err)
		}
		var others [2]net.Listener
		for i := range others {
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			others[i] = l
		}
		here, network := others[0].Addr().String(), others[1].Addr().String()
		in.configText(fmt.Sprintf(`{"listen": %q, "network_listen": %q, "backup_every": "off"}`, here, network))
		ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
		read, write := io.Pipe()
		exit := make(chan int, 1)
		go func() {
			getenv := func(name string) string { return map[string]string{"FIPNI_LANG": lang}[name] }
			exit <- Run(ctx, []string{"serve", "--data", in.dir}, getenv, strings.NewReader(""), write, write)
			write.Close()
		}()
		var said strings.Builder
		waited := map[string]int{}
		for lines := bufio.NewScanner(read); lines.Scan(); {
			line := lines.Text()
			said.WriteString(line + "\n")
			switch {
			case strings.HasPrefix(line, here+waiting):
				waited[here]++
				others[0].Close()
			case strings.HasPrefix(line, network+waiting):
				waited[network]++
				others[1].Close()
			case strings.Contains(line, "http://"+here+"/mcp"):
				stop()
			}
		}
		if code := <-exit; code != exitOK || waited[here] != 1 || waited[network] != 1 {
			t.Errorf("%s: exit %d, waited %v:\n%s", lang, code, waited, said.String())
		}
		stop()
	}
}
