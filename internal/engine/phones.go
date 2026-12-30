// homewend — Copyright (C) 2026 ruvido
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ruvido/homewend/internal/atomicfile"
	"github.com/ruvido/homewend/internal/library"
)

// Phone is a phone paired with this computer (docs/phone.md). Its token is
// kept as a hash: phones.json read by someone else lets no phone in.
type Phone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is Computer for another computer that sends its photos here, ""
	// for a phone.
	Kind    string    `json:"kind,omitempty"`
	Profile string    `json:"profile"` // the library's folder its photos go in
	Token   string    `json:"token"`   // SHA-256 of the token, hex
	Paired  time.Time `json:"paired"`
	Seen    time.Time `json:"seen,omitzero"`
	Backup  time.Time `json:"backup,omitzero"` // the last photo it brought in
	Photos  int       `json:"photos"`          // brought in, since paired
	// Left are the photos its last backup said the library lacks and did
	// not bring: more than 0, that backup stopped before the end.
	Left int `json:"left,omitempty"`
	// Paused is a backup halted by Pause on the phone, until it goes again.
	Paused bool `json:"paused,omitempty"`
	// Permit is the newest the license server gave for it (docs/license.md).
	Permit string `json:"permit,omitempty"`
	// Seat and Install are a permit it waits for, the server away as it
	// paired or a seat given back: its seat, or the trial for its own
	// install id.
	Seat    bool   `json:"seat,omitempty"`
	Install string `json:"install,omitempty"`
	// Device is the install id it paired with, kept for good, unlike
	// Install: paired again after a reinstall, it is the same phone.
	Device string `json:"device,omitempty"`
	// Short is the short edge of its screen it last asked screen copies for
	// (ScreenShort): theirs are made ahead at that size.
	Short int `json:"short,omitempty"`
	// OwnerID is its profile's owner id (Phones.Owners), as PhoneOf and Pair
	// give it.
	OwnerID string `json:"-"`
	// PermitError is why the server gave it no permit, as the phone is told
	// at pairing: "trial_used", "no_seat", "other_person", "no_changes".
	PermitError string `json:"permitError,omitempty"`
}

// Phones is phones.json: the phones, the port they reach this computer on,
// and the phones unpaired, kept as their history.
type Phones struct {
	Port     int        `json:"port,omitempty"`
	Phones   []Phone    `json:"phones"`
	Unpaired []Unpaired `json:"unpaired,omitempty"`
	// Owners are the owner id of each profile a phone was paired into
	// (docs/marks.md): random, made the first time one is, and kept when the
	// profile is renamed, so that a phone knows the library is still its
	// person's under the new name.
	Owners map[string]string `json:"owners,omitempty"`
	// Refreshed is when the permits were last renewed, and Release the
	// phones removed whose seat the server has not taken back yet.
	Refreshed time.Time `json:"refreshed,omitzero"`
	Release   []string  `json:"release,omitempty"`
}

// waiting says whether phone waits for a permit the server did not answer.
func (p Phone) waiting() bool { return p.Kind != Computer && (p.Seat || p.Install != "") }

// ownerOf is profile's owner id, made if it has none yet; made, whether it was.
func (p *Phones) ownerOf(profile string) (id string, made bool) {
	if id := p.Owners[profile]; id != "" {
		return id, false
	}
	if p.Owners == nil {
		p.Owners = map[string]string{}
	}
	p.Owners[profile] = rand.Text()
	return p.Owners[profile], true
}

// ownerFor is profile's owner id, made if it has none yet.
func ownerFor(profile string) string {
	var id string
	UpdatePhones(func(p *Phones) error { id, _ = p.ownerOf(profile); return nil })
	return id
}

// Unpaired is a phone no longer paired: what it brought, and who ended it.
type Unpaired struct {
	Name    string    `json:"name"`
	Profile string    `json:"profile"`
	Paired  time.Time `json:"paired"`
	Ended   time.Time `json:"unpaired"`
	Photos  int       `json:"photos"`
	By      string    `json:"by"` // "phone" or "computer"
}

var (
	// ErrBadCode is a pairing code wrong, used, or too old.
	ErrBadCode = errors.New("the code is wrong, used, or too old")
	// ErrNotThisHash is a file whose bytes are not the hash it was sent as.
	ErrNotThisHash = errors.New("the bytes are not the photo named")
	// ErrNotBroughtIn is a photo received whole that the import left out.
	ErrNotBroughtIn = errors.New("the photo was received but not brought in")
	// ErrNoPhone is a token no paired phone has.
	ErrNoPhone = errors.New("this phone is not paired")
)

// codeLife is how long a pairing code is good for: the person is in front of
// both screens.
const codeLife = 5 * time.Minute

// phonesMu holds one change of phones.json at a time: two phones back up at
// once, each telling when it was last seen.
var phonesMu sync.Mutex

// pairing is the one code shown on the computer, and the profile chosen
// before it: a new code replaces it, a phone that uses it ends it. The
// phone's id is made with it.
var pairing struct {
	sync.Mutex
	code, profile, phone string
	until                time.Time
}

func phonesPath() (string, error) {
	dir, err := configDir()
	return filepath.Join(dir, "phones.json"), err
}

// LoadPhones reads phones.json; none yet is no phones.
func LoadPhones() (Phones, error) {
	path, err := phonesPath()
	if err != nil {
		return Phones{}, err
	}
	return readJSON[Phones](path)
}

func readJSON[T any](path string) (T, error) {
	var v T
	data, err := readKept(path)
	if errors.Is(err, fs.ErrNotExist) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return v, fmt.Errorf("reading %s: %w", path, err)
	}
	return v, nil
}

// readKept is the file at path, from the disk only when it changed since
// the last read (atomicfile.Same): a request reads the settings and phones.json.
func readKept(path string) ([]byte, error) {
	info, statErr := atomicfile.Stat(path)
	if k, ok := readsKept.Load(path); ok && statErr == nil && atomicfile.Same(k.(keptFile).info, info) {
		return k.(keptFile).data, nil
	}
	var data []byte
	err := whenFree(func() (err error) {
		data, err = os.ReadFile(path)
		return err
	})
	// Stated before it was read: changed in between, it is read again next.
	if err == nil && statErr == nil {
		readsKept.Store(path, keptFile{info: info, data: data})
	}
	return data, err
}

// readsKept is each file readKept read, by path.
var readsKept sync.Map

type keptFile struct {
	info os.FileInfo
	data []byte
}

// UpdatePhones changes phones.json as it is now and writes it.
func UpdatePhones(change func(*Phones) error) (Phones, error) {
	phonesMu.Lock()
	defer phonesMu.Unlock()
	path, err := phonesPath()
	if err != nil {
		return Phones{}, err
	}
	p, err := readJSON[Phones](path)
	if err != nil {
		return p, err
	}
	if err := change(&p); err != nil {
		return p, err
	}
	return p, writeJSON(path, p)
}

// StartPairing makes the code a phone sends to pair, for profile; none
// when every seat of the library's license is another person's
// (ErrOtherPerson). The seat is asked as the phone pairs.
func StartPairing(profile string) (string, error) {
	if err := CheckProfile(profile); err != nil {
		return "", err
	}
	// The card opened again keeps the phone's id: the answer to the one
	// before is not taken for a cancel.
	pairing.Lock()
	phone := cmp.Or(pairing.phone, rand.Text()[:8])
	pairing.phone = phone
	pairing.Unlock()
	// The seats of phones removed go back first: the one the phone will ask
	// for may be theirs (LC5b, a phone unpaired to make room).
	releaseSeats()
	if err := roomFor(profile); err != nil {
		return "", err
	}
	pairing.Lock()
	defer pairing.Unlock()
	// Cancelled while the server answered, or used by a phone: no code.
	if pairing.phone != phone {
		return "", context.Canceled
	}
	pairing.code, pairing.profile, pairing.until = rand.Text(), profile, time.Now().Add(codeLife)
	return pairing.code, nil
}

// StopPairing forgets the code: the person closed the card.
func StopPairing() {
	pairing.Lock()
	pairing.code, pairing.phone = "", ""
	pairing.Unlock()
}

// Pair takes the code the phone read, once, and gives the phone its token,
// and its permit: its person's seat, or a trial's for its install id. A
// permit refused pairs it all the same, the reason in PermitError.
func Pair(code, name, install, kind string) (Phone, string, error) {
	pairing.Lock()
	ok := pairing.code != "" && time.Now().Before(pairing.until) &&
		subtle.ConstantTimeCompare([]byte(code), []byte(pairing.code)) == 1
	profile, id := pairing.profile, pairing.phone
	if ok {
		pairing.code, pairing.phone = "", ""
	}
	pairing.Unlock()
	if !ok && kind == Computer {
		profile, id, ok = takeComputerCode(code)
	}
	if !ok {
		return Phone{}, "", ErrBadCode
	}
	token := rand.Text()
	// Its seat, or the trial if there is no license; the server away, asked
	// for at hello and by the hour.
	phone := Phone{ID: id, Name: name, Profile: profile, Token: hashText(token), Paired: time.Now(), Device: install,
		OwnerID: ownerFor(profile)}
	if kind == Computer {
		phone.Kind = Computer
	} else {
		phone.Seat, phone.Install = true, install
		phone = askPermit(phone)
	}
	_, err := UpdatePhones(func(p *Phones) error {
		phone.Name = p.freeName(profile, name, install)
		p.Phones = append(p.Phones, phone)
		return nil
	})
	return phone, token, err
}

// freeName is name, or name with the first number from 2 that makes it no
// other phone's of profile: the Phones table and the photos' source
// (local/<name>) tell a person's phones apart by it. Two of one model under
// one profile, two iPhones that may not read their own names and send
// "iPhone". A phone paired again, its install id outliving a reinstall, is
// the same phone: it keeps its name, so its photos stay in one source.
func (p *Phones) freeName(profile, name, install string) string {
	name = strings.TrimSpace(name)
	free := name
	for n := 2; slices.ContainsFunc(p.Phones, func(ph Phone) bool {
		same := install != "" && ph.Device == install
		return ph.Profile == profile && !same && strings.EqualFold(strings.TrimSpace(ph.Name), free)
	}); n++ {
		free = fmt.Sprintf("%s (%d)", name, n)
	}
	return free
}

// Pairing says whether the code shown is still waiting for a phone.
func Pairing() bool {
	pairing.Lock()
	defer pairing.Unlock()
	return pairing.code != "" && time.Now().Before(pairing.until)
}

// seenEvery is how often a phone that keeps asking is noted seen.
const seenEvery = 10 * time.Second

var errSeen = errors.New("seen just now")

// PhoneOf is the phone with this token, and notes it seen.
func PhoneOf(token string) (Phone, error) {
	want := hashText(token)
	var phone Phone
	_, err := UpdatePhones(func(p *Phones) error {
		i := slices.IndexFunc(p.Phones, func(ph Phone) bool {
			return subtle.ConstantTimeCompare([]byte(ph.Token), []byte(want)) == 1
		})
		if i < 0 {
			return ErrNoPhone
		}
		phone = p.Phones[i]
		// Paired before owner ids, it is given one at once.
		var made bool
		phone.OwnerID, made = p.ownerOf(phone.Profile)
		// A phone asks for thousands of small copies in a row: the file is
		// not written for each.
		if time.Since(phone.Seen).Abs() < seenEvery && !made {
			return errSeen
		}
		p.Phones[i].Seen = time.Now()
		return nil
	})
	if errors.Is(err, errSeen) {
		err = nil
	}
	return phone, err
}

// Unpair forgets a phone, unpaired by "phone" or "computer": its token lets
// it in no more, its history stays, and its seat is given back.
func Unpair(id, by string) error {
	defer stopWaiting(id)
	defer forgetBackup(id)
	found, computer := false, false
	_, err := UpdatePhones(func(p *Phones) error {
		i := slices.IndexFunc(p.Phones, func(ph Phone) bool { return ph.ID == id })
		if i < 0 {
			return nil
		}
		ph := p.Phones[i]
		p.Unpaired = append(p.Unpaired, Unpaired{Name: ph.Name, Profile: ph.Profile, Paired: ph.Paired, Ended: time.Now(), Photos: ph.Photos, By: by})
		p.Phones = slices.Delete(p.Phones, i, i+1)
		found, computer = true, ph.Kind == Computer
		return nil
	})
	if found {
		forgetPhone(id)
		if !computer {
			releaseLater(id)
		}
		// Its folders hide nothing once it is no longer paired (phoneSet):
		// a library away now keeps the rows, inert.
		_ = withCatalog(func(c *library.Catalog) error { return c.DropPhone(id) })
		lookNow()
	}
	return err
}

func hashText(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// PhoneCert is the listener's certificate, made once and kept beside
// phones.json, and the SHA-256 of its public key the phone pins.
func PhoneCert() (tls.Certificate, []byte, error) {
	dir, err := configDir()
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	certFile, keyFile := filepath.Join(dir, "phone-cert.pem"), filepath.Join(dir, "phone-key.pem")
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if errors.Is(err, fs.ErrNotExist) {
		cert, err = makeCert(certFile, keyFile)
	}
	if err != nil {
		return cert, nil, err
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return cert, nil, err
	}
	pin := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	return cert, pin[:], nil
}

// makeCert makes a self-signed certificate: the phone trusts it by its key,
// pinned at pairing, so no name or authority in it is checked.
func makeCert(certFile, keyFile string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "Homewend"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(30, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	if err := os.MkdirAll(filepath.Dir(certFile), 0o755); err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return tls.Certificate{}, err
	}
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return tls.Certificate{}, err
	}
	return tls.LoadX509KeyPair(certFile, keyFile)
}

// Held is what a phone is told of the photos it asks about.
type Held struct {
	Have     []string `json:"have"`
	Out      []string `json:"out"`
	Archived []string `json:"archived"`
	// Its library's marks; none with no library, or one that keeps none.
	*library.Shelf
	// The library's id and the phone's permit (docs/license.md).
	Library string `json:"library,omitempty"`
	Permit  string `json:"permit,omitempty"`
}

// Have splits the hashes phone asks about, by its own library: in it with
// their file in place, or deleted from it and kept out of every import;
// archived are those of have that are archived. A photo another library has
// is in neither list: whether this one is to have it too is said by sending
// it, with its name, and it is then not read (ReceivePhoto). A question brings
// nothing in: the phone asks about photos it means to delete as well.
func Have(phone Phone, hashes []string) (Held, error) {
	out := Held{Have: []string{}, Out: []string{}, Archived: []string{}}
	out.Library, out.Permit = PermitOf(phone)
	root, catalog, err := lookAtLibrary()
	if err != nil {
		return out, err
	}
	// A library with no catalog yet lacks them all.
	if catalog == nil {
		backupAsked(phone, hashes, out)
		return out, nil
	}
	defer catalog.Close()
	all, err := library.HoldsAll(catalog, root, phone.Profile, hashes)
	if err != nil {
		return out, err
	}
	for _, h := range hashes {
		switch held := all[h]; {
		case held.Out():
			out.Out = append(out.Out, h)
		case held.Known:
			out.Have = append(out.Have, h)
			if held.Archived {
				out.Archived = append(out.Archived, h)
			}
		}
	}
	backupAsked(phone, hashes, out)
	shelf, err := catalog.Shelf(phone.Profile)
	if errors.Is(err, library.ErrNoMarks) {
		return out, nil
	}
	out.Shelf = &shelf
	return out, err
}

// MarkOf is Mark on phone's photos of these hashes, no other library's; with
// the library away an error, or the phone would forget what it queued.
func MarkOf(phone Phone, state library.State, hashes []string, on bool) ([]string, error) {
	keys := make([]library.Key, len(hashes))
	for i, h := range hashes {
		keys[i] = library.Key{Hash: h, Profile: phone.Profile}
	}
	_, c, err := openHere(library.OpenCatalog)
	if err != nil || c == nil {
		return []string{}, err
	}
	marked, err := markIn(c, state, keys, on)
	done := make([]string, len(marked))
	for i, k := range marked {
		done[i] = k.Hash
	}
	return done, err
}

// PhoneLibrary is what a phone is told of the library it backs up into:
// its disk, and how many photos its profile holds there. Known is false
// when there is no library.
type PhoneLibrary struct {
	Known  bool
	Free   int64
	Total  int64
	Photos int
	// Bytes the library's files take, by kind: "video", "raw", "" photos.
	Bytes map[string]int64
}

// LibraryOf is what the library is for phone.
func LibraryOf(phone Phone) (PhoneLibrary, error) {
	root, catalog, err := lookAtLibrary()
	if err != nil || root == "" {
		return PhoneLibrary{}, err
	}
	if catalog != nil {
		defer catalog.Close()
	}
	l := PhoneLibrary{Known: true}
	if l.Free, l.Total, err = Space(root); err != nil || catalog == nil {
		return l, err
	}
	if l.Photos, err = catalog.Count(library.Filter{Profile: phone.Profile}); err != nil {
		return l, err
	}
	l.Bytes, err = catalog.BytesByKind()
	return l, err
}

// Received is what became of a photo a phone sent.
type Received struct {
	Path string `json:"path,omitempty"` // where the library holds it
	Out  bool   `json:"out,omitempty"`  // deleted here: not brought back
	New  bool   `json:"-"`              // placed by this call
}

// ReceivePhoto brings in one photo from phone: written inside the library,
// checked against hash, imported as a card's file is, into the phone's
// profile, then its upload removed. The bytes arrive before the library's
// turn is taken: a slow phone does not hold up a card's import. Those another
// library has are not read from the phone. card is what another computer
// knows of it, nil for a phone's, which says it in calls of their own.
func ReceivePhoto(ctx context.Context, phone Phone, hash, name string, size int64, card *library.Card, body io.Reader) (Received, error) {
	if card != nil {
		if err := card.Check(); err != nil {
			return Received{}, err
		}
	}
	end := backupSending(phone)
	got, err := receivePhoto(ctx, phone, hash, name, size, card, body)
	// Cut off: the phone closed the request before its last byte, or gave
	// up waiting once they were in. One that left the Wi-Fi is the silence.
	end(hash, err == nil && got.Path != "", ctx.Err() != nil || errors.Is(err, io.ErrUnexpectedEOF))
	return got, err
}

func receivePhoto(ctx context.Context, phone Phone, hash, name string, size int64, card *library.Card, body io.Reader) (Received, error) {
	root, catalog, err := lookAtLibrary()
	if err != nil {
		return Received{}, err
	}
	key := library.Key{Hash: hash, Profile: phone.Profile}
	var elsewhere bool
	if catalog != nil {
		held, err := library.Holds(catalog, root, key)
		elsewhere = held.Elsewhere != ""
		catalog.Close()
		// Asked back, one deleted comes in; one in the Trash is restored there.
		back := card != nil && card.Back && held.Deleted && !held.Trashed
		if err != nil || held.Out() && !back {
			return Received{Out: held.Out()}, err
		}
		// An app's preview is looked at again: what its card says is not only
		// of the file.
		if held.Known && !back && (card == nil || card.Preview == nil) {
			return Received{Path: held.Path}, nil
		}
	}
	if root == "" {
		return Received{}, ErrNoLibrary
	}
	if err := fits(root, size); !elsewhere && err != nil {
		return Received{}, err
	}
	// Busy now is said before a byte is read: a video is not sent again and
	// again over the network while a card's import runs.
	unlock, err := takeLibrary(ctx, root)
	if err != nil {
		return Received{}, err
	}
	unlock()
	// A folder of each request's own, on the library's disk: placing is a
	// rename, and a phone that sends again before an answer, or two files
	// at once, removes no other upload.
	phones := filepath.Join(root, library.WorkDir, "phone")
	if err := os.MkdirAll(phones, 0o755); err != nil {
		return Received{}, err
	}
	dir, err := os.MkdirTemp(phones, phone.ID+"-")
	if err != nil {
		return Received{}, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, filepath.Base(filepath.Clean("/"+name)))
	// In its turn: what is read of another library's file is what is linked.
	known := ""
	if elsewhere {
		if unlock, err = waitLibrary(ctx, root, nil); err != nil {
			return Received{}, err
		}
		if sharedInto(file, root, hash) {
			known = hash
		} else {
			unlock()
		}
	}
	if known == "" {
		if err := receive(file, hash, body); err != nil {
			return Received{}, err
		}
		// Its bytes are here: it waits its turn rather than being sent again.
		if unlock, err = waitLibrary(ctx, root, nil); err != nil {
			return Received{}, err
		}
	}
	defer unlock()
	// Its profile renamed while it waited, it goes in the new name; unpaired
	// meanwhile, its bytes are here and in it goes.
	now, err := LoadPhones()
	if err != nil {
		return Received{}, err
	}
	if i := slices.IndexFunc(now.Phones, func(ph Phone) bool { return ph.ID == phone.ID }); i >= 0 {
		phone.Profile, key.Profile = now.Phones[i].Profile, now.Phones[i].Profile
	}
	rw, err := library.OpenCatalog(catalogPath(root))
	if err != nil {
		return Received{}, err
	}
	defer rw.Close()
	// Its first backup with a source of its own: those before become the phones'.
	rw.Phones = phoneSetOf(now)
	if err := rw.MoveBackups(); err != nil {
		return Received{}, err
	}
	folder := library.Folder{Root: dir, Items: []library.Item{{Path: file, Capture: library.Capture{Source: library.NoDate}}}}
	if card != nil {
		// Beside the photo's folder: it is no file of it.
		beside, err := os.MkdirTemp(phones, phone.ID+"-")
		if err != nil {
			return Received{}, err
		}
		defer os.RemoveAll(beside)
		if folder, err = card.Folder(file, beside); err != nil {
			return Received{}, err
		}
	}
	folder.Items[0].Hash = known
	opt := receivedAs(phone)
	// Picked: a phone's every photo comes in, a screenshot too, which a
	// card's look would set apart.
	how := library.ImportOptions{Link: canLink(dir), Fits: func(n int64) error { return fits(root, n) },
		// Its folder is made here for one photo: only its name may date it,
		// or its card.
		Asked: library.Asked{Choice: &library.Choice{Pick: []string{filepath.Base(file)}}, Dating: map[string]string{".": library.DateFromName}}}
	if card != nil && card.Back {
		how.BringBack = []string{library.BringAllBack}
	}
	// Every byte is here and checked: a phone that drops the connection now
	// (a timeout, the Wi-Fi) does not throw the photo away; its next
	// /v1/have finds it.
	done, err := library.Import(context.WithoutCancel(ctx), folder, root, rw, opt, how, nil)
	if err != nil {
		return Received{}, err
	}
	if card != nil && card.Preview != nil && done.Last != "" {
		if err := library.NoteLooked(root, phone.Profile, library.Preview{Hash: hash, Card: card.Digest()}, done.Last); err != nil {
			return Received{}, err
		}
	}
	at, _, err := rw.PathOf(key)
	if err != nil {
		return Received{}, err
	}
	// Not in, and no error: never answered as "already there", or the phone
	// would not send it again.
	if at == "" {
		// An app's preview of a photo the library has, or had: the photo
		// has all it said.
		if done.InLibrary+done.Deleted > 0 {
			return Received{Out: done.Deleted > 0}, nil
		}
		return Received{}, ErrNotBroughtIn
	}
	if done.Placed == 0 {
		return Received{Path: at}, nil
	}
	_, err = UpdatePhones(func(p *Phones) error {
		if i := slices.IndexFunc(p.Phones, func(ph Phone) bool { return ph.ID == phone.ID }); i >= 0 {
			p.Phones[i].Backup = time.Now()
			p.Phones[i].Photos++
		}
		return nil
	})
	return Received{Path: at, New: true}, err
}

// sharedInto makes file a second name for the photo of hash in another
// library, or a copy where the disk has no hard links, and says whether it
// did: if not, the phone's bytes are the ones.
func sharedInto(file, root, hash string) bool {
	_, catalog, err := lookAtLibrary()
	if err != nil || catalog == nil {
		return false
	}
	defer catalog.Close()
	from, err := library.Shared(catalog, root, hash, "")
	if err != nil || from == "" {
		return false
	}
	if os.Link(from, file) == nil {
		return true
	}
	f, err := os.Open(from)
	if err != nil {
		return false
	}
	defer f.Close()
	return receive(file, hash, f) == nil
}

// receive writes body to file and checks it is the photo of hash.
func receive(file, hash string, body io.Reader) error {
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	sum := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, sum), body)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(sum.Sum(nil)) != hash {
		return ErrNotThisHash
	}
	return nil
}

// fits says whether size bytes fit on the library's disk.
func fits(root string, size int64) error {
	free, err := Free(root)
	if err != nil {
		return err
	}
	if size > free {
		return NoSpaceError{Need: size, Free: free}
	}
	return nil
}
