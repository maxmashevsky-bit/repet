package bottransport

import (
	"net/http"
	"testing"
)

func TestClientUsesOnlyPrivateOriginsAndNoProxy(t *testing.T) {
	for _, origin := range []string{"", "http://bot-api:8082/", "https://192.168.1.5:8082", "http://[::1]:8082"} {
		_, client, err := Client(origin, nil)
		if err != nil || client.Transport.(*http.Transport).Proxy != nil {
			t.Fatalf("private bot client %q: %v", origin, err)
		}
		if client.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
			t.Fatal("bot client allowed a redirect")
		}
	}
	for _, origin := range []string{"https://repet.example.test", "http://1.1.1.1", "http://bot-api:8082/path", "http://secret@bot-api:8082", "http://bot-api:8082?forward=1"} {
		if _, _, err := Client(origin, nil); err == nil {
			t.Fatalf("accepted invalid internal origin %q", origin)
		}
	}
}
