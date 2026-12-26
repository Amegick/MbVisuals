// MB Visuals in locale: pagina, librerie e collegamento tra dispositivi in un solo file.
package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed index.html offline
var files embed.FS

const port = "8000"

var (
	hosts  = []string{"cdn.jsdelivr.net", "cdnjs.cloudflare.com", "fonts.googleapis.com", "fonts.gstatic.com", "storage.googleapis.com"}
	types  = map[string]string{"js": "text/javascript", "mjs": "text/javascript", "wasm": "application/wasm", "css": "text/css; charset=utf-8", "woff2": "font/woff2"}
	fontRe = regexp.MustCompile(`https://(fonts\.gstatic\.com/[^)\s]+)`)
	hostRe = regexp.MustCompile(`^[A-Za-z0-9.\-]+(:\d+)?$`)
	client = &http.Client{Timeout: 60 * time.Second}
	lock   sync.Mutex
	peers  = map[string]*peer{}
	store  string
)

type peer struct {
	token string
	conn  net.Conn
	mu    sync.Mutex
}

func kind(rest string) string {
	if strings.HasPrefix(rest, "fonts.googleapis.com") {
		return "css"
	}
	p := strings.SplitN(rest, "?", 2)[0]
	return strings.ToLower(p[strings.LastIndex(p, ".")+1:])
}

// fetch restituisce https://<rest>: prima la copia interna, poi quella su disco, poi internet.
func fetch(rest string) ([]byte, error) {
	sum := sha1.Sum([]byte(rest))
	name := hex.EncodeToString(sum[:]) + ".bin"
	if d, err := files.ReadFile("offline/" + name); err == nil {
		return d, nil
	}
	path := filepath.Join(store, name)
	if d, err := os.ReadFile(path); err == nil {
		return d, nil
	}
	req, err := http.NewRequest("GET", "https://"+rest, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/130 Safari/537.36")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New(res.Status)
	}
	d, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(store, 0o755); err != nil {
		return nil, err
	}
	return d, os.WriteFile(path, d, 0o644)
}

func page() string {
	d, _ := files.ReadFile("index.html")
	return string(d)
}

func localize(s, base string) string {
	for _, h := range hosts {
		s = strings.ReplaceAll(s, "https://"+h+"/", base+"/cdn/"+h+"/")
	}
	return s
}

// prepare scarica tutto in ./offline (usato solo quando si compila).
func prepare() {
	html := page()
	urls := map[string]bool{}
	for _, re := range []string{`(?:src|href)="(https://[^"]+)"`, `'(https://[^']+\.(?:js|tflite))'`} {
		for _, m := range regexp.MustCompile(re).FindAllStringSubmatch(html, -1) {
			urls[m[1]] = true
		}
	}
	if mp := regexp.MustCompile(`https://cdn\.jsdelivr\.net/npm/@mediapipe/tasks-vision@[\d.]+`).FindString(html); mp != "" {
		urls[mp+"/vision_bundle.mjs"] = true
		for _, n := range []string{"internal.js", "internal.wasm", "nosimd_internal.js", "nosimd_internal.wasm"} {
			urls[mp+"/wasm/vision_wasm_"+n] = true
		}
	}
	bad := 0
	get := func(rest string) []byte {
		d, err := fetch(rest)
		if err != nil {
			fmt.Println("NON SCARICATO:", rest, err)
			bad++
		}
		return d
	}
	for u := range urls {
		rest := strings.TrimPrefix(u, "https://")
		d := get(rest)
		if kind(rest) == "css" {
			for _, m := range fontRe.FindAllSubmatch(d, -1) {
				get(string(m[1]))
			}
		}
	}
	if bad > 0 {
		os.Exit(1)
	}
}

func lanIP() string {
	if c, err := net.Dial("udp4", "10.255.255.255:1"); err == nil {
		defer c.Close()
		if ip := c.LocalAddr().(*net.UDPAddr).IP; !ip.IsLoopback() {
			return ip.String()
		}
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			return n.IP.String()
		}
	}
	return "127.0.0.1"
}

func send(p *peer, op byte, data []byte) error {
	head := []byte{0x80 | op}
	switch n := len(data); {
	case n < 126:
		head = append(head, byte(n))
	case n < 65536:
		head = binary.BigEndian.AppendUint16(append(head, 126), uint16(n))
	default:
		head = binary.BigEndian.AppendUint64(append(head, 127), uint64(n))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err := p.conn.Write(append(head, data...))
	return err
}

func sendJSON(p *peer, v any) error {
	d, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return send(p, 1, d)
}

func readFrame(r *bufio.Reader) (fin bool, op byte, data []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(r, h[:]); err != nil {
		return
	}
	fin, op = h[0]&128 != 0, h[0]&15
	n := uint64(h[1] & 127)
	if n == 126 {
		var x uint16
		err = binary.Read(r, binary.BigEndian, &x)
		n = uint64(x)
	} else if n == 127 {
		err = binary.Read(r, binary.BigEndian, &n)
	}
	if err != nil || n > 1<<20 {
		err = errors.New("messaggio non valido")
		return
	}
	var mask [4]byte
	if h[1]&128 != 0 {
		if _, err = io.ReadFull(r, mask[:]); err != nil {
			return
		}
	}
	data = make([]byte, n)
	_, err = io.ReadFull(r, data)
	for i := range data {
		data[i] ^= mask[i%4]
	}
	return
}

// signal usa lo stesso protocollo del servizio PeerJS.
func signal(w http.ResponseWriter, r *http.Request) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetDeadline(time.Time{})
	sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", base64.StdEncoding.EncodeToString(sum[:]))
	if rw.Flush() != nil {
		return
	}
	me := r.URL.Query().Get("id")
	p := &peer{token: r.URL.Query().Get("token"), conn: conn}
	lock.Lock()
	old := peers[me]
	taken := me == "" || (old != nil && old.token != p.token)
	if !taken {
		peers[me] = p
	}
	lock.Unlock()
	if taken {
		sendJSON(p, map[string]any{"type": "ID-TAKEN", "payload": map[string]string{"msg": "ID is taken"}})
		return
	}
	defer func() {
		lock.Lock()
		if peers[me] == p {
			delete(peers, me)
		}
		lock.Unlock()
	}()
	sendJSON(p, map[string]string{"type": "OPEN"})
	var buf []byte
	for {
		fin, op, data, err := readFrame(rw.Reader)
		if err != nil || op == 8 || len(buf) > 1<<20 {
			return
		}
		if op == 9 {
			send(p, 10, data)
		}
		if op > 2 {
			continue
		}
		buf = append(buf, data...)
		if !fin {
			continue
		}
		var msg map[string]any
		err = json.Unmarshal(buf, &msg)
		buf = nil
		if err != nil {
			continue
		}
		dst, _ := msg["dst"].(string)
		if dst == "" {
			continue
		}
		msg["src"] = me
		lock.Lock()
		other := peers[dst]
		lock.Unlock()
		if other == nil || sendJSON(other, msg) != nil {
			if t := msg["type"]; t != "LEAVE" && t != "EXPIRE" {
				sendJSON(p, map[string]string{"type": "EXPIRE", "src": dst, "dst": me})
			}
		}
	}
}

func handle(w http.ResponseWriter, r *http.Request) {
	base := "http://localhost:" + port
	if hostRe.MatchString(r.Host) {
		base = "http://" + r.Host
	}
	w.Header().Set("Cache-Control", "no-cache")
	switch path := r.URL.Path; {
	case path == "/peerjs" && strings.EqualFold(r.Header.Get("Upgrade"), "websocket"):
		signal(w, r)
	case path == "/peerjs/id":
		b := make([]byte, 10)
		rand.Read(b)
		io.WriteString(w, hex.EncodeToString(b))
	case path == "/" || path == "/index.html":
		url, _ := json.Marshal("http://" + lanIP() + ":" + port + "/")
		boot := `<head><script>window.MB_URL=` + string(url) + `;window.MB_PEER={host:location.hostname,port:` + port + `,path:"/",secure:false,config:{iceServers:[]}}</script>`
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, strings.Replace(localize(page(), base), "<head>", boot, 1))
	case strings.HasPrefix(path, "/cdn/"):
		rest := strings.TrimPrefix(r.RequestURI, "/cdn/")
		allowed := false
		for _, h := range hosts {
			allowed = allowed || strings.HasPrefix(rest, h+"/")
		}
		if !allowed || strings.Contains(rest, "..") {
			http.NotFound(w, r)
			return
		}
		d, err := fetch(rest)
		if err != nil {
			http.Error(w, "non disponibile senza internet", 502)
			return
		}
		if kind(rest) == "css" {
			d = []byte(localize(string(d), base))
		}
		t := types[kind(rest)]
		if t == "" {
			t = "application/octet-stream"
		}
		w.Header().Set("Content-Type", t)
		w.Write(d)
	default:
		http.NotFound(w, r)
	}
}

func openBrowser(url string) {
	if runtime.GOOS == "windows" {
		exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	} else {
		exec.Command("xdg-open", url).Start()
	}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-prepare" {
		store = "offline"
		prepare()
		return
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	store = filepath.Join(dir, "MBVisuals")
	local := "http://localhost:" + port
	l, err := net.Listen("tcp", ":"+port)
	if err != nil {
		// già aperto: basta riaprire la pagina
		openBrowser(local)
		return
	}
	fmt.Println("Su questo computer: ", local)
	fmt.Println("Da telefono o TV:    http://" + lanIP() + ":" + port)
	fmt.Println("\nLascia aperta questa finestra mentre usi MB Visuals.")
	openBrowser(local)
	fmt.Println(http.Serve(l, http.HandlerFunc(handle)))
}
