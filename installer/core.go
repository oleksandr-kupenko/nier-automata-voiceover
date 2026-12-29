// Builds the Ukrainian voice-over from the player's own game files plus the speech package.
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
)

type Clip struct {
	W uint32      `json:"w"` // wem id
	C int         `json:"c"` // 1 = 5.1 cutscene
	N int         `json:"n"` // samples in the result
	S [][]float64 `json:"s"` // chunk, offset, length, start, gain[, 6 channel gains]
}
type Pack struct {
	Version string            `json:"version"`
	Size    int64             `json:"size"`
	Orig    map[string]string `json:"orig"`
	Added   []string          `json:"added"`
	Chunks  int               `json:"chunks"`
	Clips   []Clip            `json:"clips"`
	Dur     [][2]uint32       `json:"dur"`
}

type Progress func(percent int, text string)

const (
	rate     = 48000
	wspLimit = 1 << 25
	waiHead  = 464
	firstEN  = 6495
	lastEN   = 12524
	en       = "English(US)"
	ramp     = 5760
	duck     = -11 // dB, the original voices stay audible under the new ones
)

var le = binary.LittleEndian

func loadPack(dir string) (*Pack, error) {
	b, err := os.ReadFile(filepath.Join(dir, "voice.json"))
	if err != nil {
		return nil, err
	}
	p := new(Pack)
	return p, json.Unmarshal(b, p)
}

type row struct {
	id, size, off uint32
	name, num     uint16
	pos           int
}
type bankRef struct {
	file string
	pos  int
}

type builder struct {
	in, out, tmp, data, vgm string // original sound dir, result sound dir, scratch dir, package dir, decoder
	pack                    *Pack
	names                   []string
	rows                    map[uint32]row
	wai, voi                []byte
	banks                   map[string][]byte
	refs                    map[uint32][]bankRef
}

func (b *builder) wsp(name, num uint16) string {
	return fmt.Sprintf("stream/%s/%s_%d_%03d.wsp", en, b.names[name], num/1000, num%1000)
}

func (b *builder) load() error {
	var err error
	if b.wai, err = os.ReadFile(filepath.Join(b.in, "WwiseStreamInfo.wai")); err != nil {
		return err
	}
	if b.voi, err = os.ReadFile(filepath.Join(b.in, "WwiseVoiceInfo.wai")); err != nil {
		return err
	}
	if len(b.wai) < waiHead+lastEN*16 {
		return errors.New("WwiseStreamInfo.wai has an unexpected size")
	}
	for i := 0; i < 11; i++ {
		s := b.wai[112+i*32 : 144+i*32]
		if k := bytes.IndexByte(s, 0); k >= 0 {
			s = s[:k]
		}
		b.names = append(b.names, string(s))
	}
	b.rows = map[uint32]row{}
	for i := firstEN; i < lastEN; i++ {
		p := waiHead + i*16
		r := row{le.Uint32(b.wai[p:]), le.Uint32(b.wai[p+4:]), le.Uint32(b.wai[p+8:]), le.Uint16(b.wai[p+12:]), le.Uint16(b.wai[p+14:]), p}
		b.rows[r.id] = r
	}
	b.banks, b.refs = map[string][]byte{}, map[uint32][]bankRef{}
	files, _ := filepath.Glob(filepath.Join(b.in, "English[(]US[)]", "*.bnk"))
	sort.Strings(files)
	for _, f := range files {
		d, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		n := filepath.Base(f)
		b.banks[n] = d
		for p := 0; p+8 <= len(d); {
			size := int(le.Uint32(d[p+4:]))
			if string(d[p:p+4]) == "HIRC" {
				q := p + 12
				for k := int(le.Uint32(d[p+8:])); k > 0; k-- {
					// type 2 = sound object, stream type 2 = streamed from a .wsp file
					if d[q] == 2 && d[q+13] == 2 {
						id := le.Uint32(d[q+14:])
						b.refs[id] = append(b.refs[id], bankRef{n, q + 9})
					}
					q += 5 + int(le.Uint32(d[q+1:]))
				}
			}
			p += 8 + size
		}
	}
	return nil
}

// decode runs the bundled decoder inside dir; relative names keep non-ASCII paths out of its arguments.
func (b *builder) decode(dir string, names []string) error {
	c := exec.Command(b.vgm, append([]string{"-o", "?f.wav"}, names...)...)
	c.Dir = dir
	hide(c)
	if o, err := c.CombinedOutput(); err != nil {
		if len(o) > 300 {
			o = o[len(o)-300:]
		}
		return fmt.Errorf("decoder: %v %s", err, o)
	}
	return nil
}

func readWav(f string) ([]int16, int, error) {
	d, err := os.ReadFile(f)
	if err != nil {
		return nil, 0, err
	}
	ch, bits := 0, 0
	for p := 12; p+8 <= len(d); {
		n := int(le.Uint32(d[p+4:]))
		switch string(d[p : p+4]) {
		case "fmt ":
			ch, bits = int(le.Uint16(d[p+10:])), int(le.Uint16(d[p+22:]))
			if le.Uint32(d[p+12:]) != rate {
				return nil, 0, errors.New("unexpected sample rate in " + filepath.Base(f))
			}
		case "data":
			if bits != 16 || ch == 0 {
				return nil, 0, errors.New("unexpected sample format in " + filepath.Base(f))
			}
			n = min(n, len(d)-p-8) / (2 * ch) * ch
			s := make([]int16, n)
			for i := range s {
				s[i] = int16(le.Uint16(d[p+8+2*i:]))
			}
			return s, ch, nil
		}
		p += 8 + n + n&1
	}
	return nil, 0, errors.New("no audio in " + filepath.Base(f))
}

// envelope ducks the original under the speech, with a ramp instead of a hard step.
func envelope(n int, c *Clip, level float64) []float32 {
	g := make([]float64, n)
	for i := range g {
		g[i] = 1
	}
	for _, s := range c.S {
		for i := int(s[3]); i < min(n, int(s[3])+int(s[2])); i++ {
			g[i] = level
		}
	}
	at := func(i int) float64 { return g[max(0, min(n-1, i))] }
	sum := 0.0
	for i := 1 - ramp/2; i <= ramp/2; i++ {
		sum += at(i)
	}
	o := make([]float32, n)
	for i := range o {
		o[i] = float32(sum / ramp)
		sum += at(i+1+ramp/2) - at(i+1-ramp/2)
	}
	return o
}

func db(x float64) float64 { return math.Pow(10, x/20) }

func header(ch, n int) []byte {
	h := make([]byte, 64)
	copy(h, "RIFF")
	le.PutUint32(h[4:], uint32(56+n))
	copy(h[8:], "WAVEfmt ")
	le.PutUint32(h[16:], 24)
	le.PutUint16(h[20:], 0xfffe)
	le.PutUint16(h[22:], uint16(ch))
	le.PutUint32(h[24:], rate)
	le.PutUint32(h[28:], uint32(rate*2*ch))
	le.PutUint16(h[32:], uint16(2*ch))
	le.PutUint16(h[34:], 16)
	le.PutUint16(h[36:], 6)
	if ch == 6 {
		copy(h[38:44], []byte{0x18, 0, 0x0f, 0x06, 0, 0})
	} else {
		copy(h[38:44], []byte{0, 0, 4, 0, 0, 0})
	}
	copy(h[44:], "JUNK")
	le.PutUint32(h[48:], 4)
	copy(h[56:], "data")
	le.PutUint32(h[60:], uint32(n))
	return h
}

func (b *builder) mix(c *Clip, orig []int16, ch int, speech [][]int16) ([]byte, error) {
	if c.C == 0 {
		x := make([]float32, c.N)
		for i := 0; i < min(len(orig)/ch, c.N); i++ {
			v := float32(0)
			for k := 0; k < ch; k++ {
				v += float32(orig[i*ch+k])
			}
			x[i] = v / float32(ch) / 32768
		}
		g := envelope(c.N, c, db(duck))
		peak := float32(0)
		for i := range x {
			x[i] *= g[i]
		}
		for q, s := range c.S {
			p, k := int(s[3]), float32(s[4])
			for i, v := range speech[q] {
				if p+i < len(x) {
					x[p+i] += float32(v) * k
				}
			}
		}
		for _, v := range x {
			peak = max(peak, v, -v)
		}
		k := float32(32767)
		if peak > .97 {
			k *= .97 / peak
		}
		o := make([]byte, 64+2*len(x))
		copy(o, header(1, 2*len(x)))
		for i, v := range x {
			le.PutUint16(o[64+2*i:], uint16(int16(v*k)))
		}
		return o, nil
	}
	if ch != 6 {
		return nil, fmt.Errorf("cutscene %d has %d channels", c.W, ch)
	}
	n := len(orig) / 6
	if n != c.N {
		return nil, fmt.Errorf("cutscene %d has an unexpected length", c.W)
	}
	g := envelope(n, c, db(duck))
	o := make([]byte, 64+12*n)
	copy(o, header(6, 12*n))
	add := make([]float32, 6*n)
	for q, s := range c.S {
		p, k := int(s[3]), float32(s[4])
		for i, v := range speech[q] {
			if p+i >= n {
				break
			}
			for j := 0; j < 6; j++ {
				add[(p+i)*6+j] += float32(v) * k * float32(s[5+j])
			}
		}
	}
	for i := 0; i < n; i++ {
		for j := 0; j < 6; j++ {
			v := float32(orig[i*6+j])/32768*g[i] + add[i*6+j]
			v = max(-.99, min(.99, v))
			le.PutUint16(o[64+2*(i*6+j):], uint16(int16(v*32767)))
		}
	}
	return o, nil
}

type job struct {
	clips  []*Clip
	speech [][][]int16
	id     int
	done   chan result
}
type result struct {
	wem [][]byte
	err error
}

func (b *builder) work(j *job) (r result) {
	dir := filepath.Join(b.tmp, fmt.Sprintf("j%d", j.id))
	if r.err = os.MkdirAll(dir, 0o755); r.err != nil {
		return
	}
	defer os.RemoveAll(dir)
	var names []string
	for _, c := range j.clips {
		w, ok := b.rows[c.W]
		if !ok {
			r.err = fmt.Errorf("clip %d is not in the index", c.W)
			return
		}
		d := make([]byte, w.size)
		f, err := os.Open(filepath.Join(b.in, filepath.FromSlash(b.wsp(w.name, w.num))))
		if err == nil {
			_, err = f.ReadAt(d, int64(w.off))
			f.Close()
		}
		if err != nil || string(d[:4]) != "RIFF" {
			r.err = fmt.Errorf("clip %d cannot be read: %v", c.W, err)
			return
		}
		n := fmt.Sprintf("%d.wem", c.W)
		if r.err = os.WriteFile(filepath.Join(dir, n), d, 0o644); r.err != nil {
			return
		}
		names = append(names, n)
	}
	if r.err = b.decode(dir, names); r.err != nil {
		return
	}
	for i, c := range j.clips {
		f := filepath.Join(dir, names[i]+".wav")
		s, ch, err := readWav(f)
		os.Remove(f)
		if err == nil {
			var o []byte
			o, err = b.mix(c, s, ch, j.speech[i])
			r.wem = append(r.wem, o)
		}
		if err != nil {
			r.err = err
			return
		}
	}
	return
}

type openWsp struct {
	num uint16
	f   *os.File
	pos int64
}

// build writes the complete set of new files to b.out and returns their names relative to it.
func (b *builder) build(stop func() bool, p Progress) (files []string, err error) {
	if err = b.load(); err != nil {
		return
	}
	if err = os.MkdirAll(filepath.Join(b.out, "stream", en), 0o755); err != nil {
		return
	}
	if err = os.MkdirAll(filepath.Join(b.out, en), 0o755); err != nil {
		return
	}
	type group struct{ name, series uint16 }
	last := map[group]uint16{}
	for _, r := range b.rows {
		g := group{r.name, r.num / 1000}
		last[g] = max(last[g], r.num)
	}
	open := map[group]*openWsp{}
	defer func() {
		for _, o := range open {
			if o.f != nil {
				o.f.Close()
			}
		}
	}()
	zero := make([]byte, 2048)
	put := func(c *Clip, w []byte) error {
		r := b.rows[c.W]
		g := group{r.name, r.num / 1000}
		o := open[g]
		if o == nil {
			n := b.wsp(g.name, last[g])
			o = &openWsp{num: last[g]}
			open[g] = o
			src, err := os.Open(filepath.Join(b.in, filepath.FromSlash(n)))
			if err != nil {
				return err
			}
			o.f, err = os.Create(filepath.Join(b.out, filepath.FromSlash(n)))
			if err == nil {
				o.pos, err = io.Copy(o.f, src)
			}
			src.Close()
			if err != nil {
				return err
			}
			files = append(files, n)
		}
		pad := -o.pos & 2047
		if _, err := o.f.Write(zero[:pad]); err != nil {
			return err
		}
		o.pos += pad
		if o.pos+int64(len(w))+2048 > wspLimit {
			if err := o.f.Close(); err != nil {
				return err
			}
			o.num++
			n := b.wsp(g.name, o.num)
			var err error
			if o.f, err = os.Create(filepath.Join(b.out, filepath.FromSlash(n))); err != nil {
				return err
			}
			o.pos = 0
			files = append(files, n)
		}
		if _, err := o.f.Write(w); err != nil {
			return err
		}
		le.PutUint32(b.wai[r.pos+4:], uint32(len(w)))
		le.PutUint32(b.wai[r.pos+8:], uint32(o.pos))
		le.PutUint16(b.wai[r.pos+14:], o.num)
		o.pos += int64(len(w))
		mem := 192064
		if c.C == 1 {
			mem = 1152064
		}
		for _, q := range b.refs[c.W] {
			d := b.banks[q.file]
			le.PutUint32(d[q.pos:], 0x10001)
			le.PutUint32(d[q.pos+9:], uint32(min(len(w), mem)))
			d[q.pos+13] &^= 8
		}
		return nil
	}

	// speech chunks are read in order, one at a time
	chunk, pcm := -1, []int16(nil)
	speech := func(s []float64) ([]int16, error) {
		if k := int(s[0]); k != chunk {
			n := fmt.Sprintf("speech_%02d.ogg", k)
			d, err := os.ReadFile(filepath.Join(b.data, n))
			if err == nil {
				err = os.WriteFile(filepath.Join(b.tmp, n), d, 0o644)
			}
			if err == nil {
				err = b.decode(b.tmp, []string{n})
			}
			if err != nil {
				return nil, err
			}
			ch := 0
			pcm, ch, err = readWav(filepath.Join(b.tmp, n+".wav"))
			os.Remove(filepath.Join(b.tmp, n+".wav"))
			os.Remove(filepath.Join(b.tmp, n))
			if err != nil || ch != 1 {
				return nil, fmt.Errorf("speech package is damaged: %v", err)
			}
			chunk = k
		}
		a, z := int(s[1]), int(s[1])+int(s[2])
		if z > len(pcm) {
			return nil, errors.New("speech package is damaged")
		}
		return pcm[a:z:z], nil
	}

	total, done := 0, 0
	for i := range b.pack.Clips {
		c := &b.pack.Clips[i]
		if len(b.refs[c.W]) == 0 {
			return nil, fmt.Errorf("clip %d has no sound object", c.W)
		}
		total += c.N * (1 + 5*c.C)
	}
	workers := max(1, min(4, runtime.NumCPU()-1))
	queue, order, quit := make(chan *job), make(chan *job, workers), make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range queue {
				j.done <- b.work(j)
			}
		}()
	}
	defer func() { close(quit); wg.Wait() }() // nothing may still use the scratch folder after return
	readErr := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(queue)
		defer close(order)
		for i, id := 0, 0; i < len(b.pack.Clips); id++ {
			j := &job{id: id, done: make(chan result, 1)}
			limit := 64
			if b.pack.Clips[i].C == 1 {
				limit = 1
			}
			for ; i < len(b.pack.Clips) && len(j.clips) < limit && (len(j.clips) == 0 || b.pack.Clips[i].C == j.clips[0].C); i++ {
				c := &b.pack.Clips[i]
				var sp [][]int16
				for _, s := range c.S {
					x, err := speech(s)
					if err != nil {
						readErr <- err
						return
					}
					sp = append(sp, x)
				}
				j.clips, j.speech = append(j.clips, c), append(j.speech, sp)
			}
			select {
			case order <- j:
			case <-quit:
				return
			}
			select {
			case queue <- j:
			case <-quit:
				return
			}
		}
	}()
	for j := range order {
		r := <-j.done
		if r.err != nil {
			return nil, r.err
		}
		if stop() {
			return nil, errStopped
		}
		for i, c := range j.clips {
			if err = put(c, r.wem[i]); err != nil {
				return nil, err
			}
			done += c.N * (1 + 5*c.C)
		}
		p(done*100/total, T("Змішую голоси..."))
	}
	select {
	case err = <-readErr:
		return nil, err
	default:
	}
	for _, o := range open {
		if _, err = o.f.Write(zero[:-o.pos&2047]); err == nil {
			err = o.f.Close()
		}
		o.f = nil
		if err != nil {
			return nil, err
		}
	}
	dur := map[uint32]float32{}
	for i := range b.pack.Clips {
		dur[b.pack.Clips[i].W] = float32(float64(b.pack.Clips[i].N) / rate)
	}
	pos := map[uint32]int{}
	for p := 24; p+12 <= len(b.voi); p += 12 {
		pos[le.Uint32(b.voi[p:])] = p
	}
	for _, d := range b.pack.Dur {
		if p, ok := pos[d[0]]; ok {
			le.PutUint32(b.voi[p+8:], math.Float32bits(dur[d[1]]))
		}
	}
	write := func(n string, d []byte) error {
		files = append(files, n)
		return os.WriteFile(filepath.Join(b.out, filepath.FromSlash(n)), d, 0o644)
	}
	if err = write("WwiseStreamInfo.wai", b.wai); err != nil {
		return
	}
	if err = write("WwiseVoiceInfo.wai", b.voi); err != nil {
		return
	}
	for n, d := range b.banks {
		if _, ok := b.pack.Orig[en+"/"+n]; ok {
			if err = write(en+"/"+n, d); err != nil {
				return
			}
		}
	}
	sort.Strings(files)
	return files, b.check()
}

// check reads every new clip back through the new index.
func (b *builder) check() error {
	open := map[string]*os.File{}
	defer func() {
		for _, f := range open {
			f.Close()
		}
	}()
	h := make([]byte, 64)
	for i := range b.pack.Clips {
		p := b.rows[b.pack.Clips[i].W].pos
		n := b.wsp(le.Uint16(b.wai[p+12:]), le.Uint16(b.wai[p+14:]))
		f := open[n]
		if f == nil {
			var err error
			if f, err = os.Open(filepath.Join(b.out, filepath.FromSlash(n))); err != nil {
				return err
			}
			open[n] = f
		}
		if _, err := f.ReadAt(h, int64(le.Uint32(b.wai[p+8:]))); err != nil || string(h[:4]) != "RIFF" || le.Uint32(h[4:])+8 != le.Uint32(b.wai[p+4:]) {
			return fmt.Errorf("self-check failed for clip %d", b.pack.Clips[i].W)
		}
	}
	return nil
}
