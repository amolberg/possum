package openrgb

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

const (
	replyTimeout     = 10 * time.Second
	detectionTimeout = 45 * time.Second
	maxPacket        = 8 << 20
)

// ErrTooOld means that the OpenRGB server doesn't speak the protocol.
var ErrTooOld = errors.New("possum needs OpenRGB 1.0 or later")

var (
	errNotOpenRGB   = errors.New("not an OpenRGB server") // something else uses the port
	errDisconnected = errors.New("the server closed the connection")
	errTimeout      = errors.New("no answer from the server")
)

// Conn is a connection to an OpenRGB server.
type Conn struct {
	conn    net.Conn
	server  *Process    // the server that possum started, or nil
	packets chan packet // closed when the connection ends
	done    chan struct{}

	mu   sync.Mutex // one request at a time
	owed map[answer]int
}

type packet struct {
	device, id uint32
	data       []byte
}

// answer identifies what a packet from the server responds to.
type answer struct {
	ack        bool // a confirmation, rather than data
	device, id uint32
}

func dial(ctx context.Context, port int) (*Conn, error) {
	d := net.Dialer{Timeout: time.Second}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	c := &Conn{conn: conn, packets: make(chan packet), done: make(chan struct{}), owed: map[answer]int{}}
	go c.read()
	if err := c.handshake(); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (c *Conn) handshake() error {
	if err := c.send(0, pktProtocolVersion, appendU32(nil, protocolVersion)); err != nil {
		return err
	}
	reply, err := c.receive(pktProtocolVersion, 2*time.Second)
	if err != nil {
		return errNotOpenRGB
	}
	if version := (&reader{data: reply}).u32(); version < protocolVersion {
		return ErrTooOld
	}
	if err := c.send(0, pktClientName, []byte("possum\x00")); err != nil {
		return err
	}
	// Supports controllers; is on the same machine.
	return c.send(0, pktClientFlags, appendU32(nil, 1<<0|1<<16))
}

func (c *Conn) send(device, packet uint32, data []byte) error {
	header := appendU32([]byte("ORGB"), device, packet, uint32(len(data)))
	c.conn.SetWriteDeadline(time.Now().Add(replyTimeout))
	_, err := c.conn.Write(append(header, data...))
	return err
}

// read passes on incoming packets until the connection ends.
func (c *Conn) read() {
	defer close(c.packets)
	for {
		header := make([]byte, 16)
		if _, err := io.ReadFull(c.conn, header); err != nil {
			return
		}
		size := binary.LittleEndian.Uint32(header[12:])
		if string(header[:4]) != "ORGB" || size > maxPacket {
			return
		}
		p := packet{binary.LittleEndian.Uint32(header[4:]), binary.LittleEndian.Uint32(header[8:]), make([]byte, size)}
		if _, err := io.ReadFull(c.conn, p.data); err != nil {
			return
		}
		select {
		case c.packets <- p:
		case <-c.done:
			return
		}
	}
}

// receive waits for a packet, skipping all others.
func (c *Conn) receive(id uint32, timeout time.Duration) ([]byte, error) {
	deadline := time.After(timeout)
	for {
		select {
		case p, ok := <-c.packets:
			if !ok {
				return nil, errDisconnected
			}
			if p.id == id {
				return p.data, nil
			}
		case <-deadline:
			return nil, errTimeout
		}
	}
}

// exchange sends a packet and waits for its answer.
//
// OpenRGB handles packets in one thread per device, and because of a race that
// thread can miss that a packet has arrived until the next one does. So the
// packet is sent again if there is no quick answer; doing the same thing twice
// does no harm. Every copy is answered at some point, in order, which is why
// the answers still owed for earlier copies are counted and skipped.
func (c *Conn) exchange(p packet, want answer) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	skip := c.owed[want]
	giveUp := time.After(replyTimeout)
	for wait := 250 * time.Millisecond; ; wait *= 2 {
		if err := c.send(p.device, p.id, p.data); err != nil {
			return nil, fmt.Errorf("OpenRGB: %w", err)
		}
		c.owed[want]++
		resend := time.After(wait)
		for waiting := true; waiting; {
			select {
			case got, ok := <-c.packets:
				if !ok {
					return nil, fmt.Errorf("OpenRGB: %w", errDisconnected)
				}
				is := answer{false, got.device, got.id}
				data := got.data
				if got.id == pktAck && len(data) == 8 {
					is = answer{true, got.device, binary.LittleEndian.Uint32(data)}
					data = data[4:]
				}
				if c.owed[is] > 0 {
					c.owed[is]--
				}
				if is != want {
					continue
				}
				if skip == 0 {
					return data, nil
				}
				skip--
			case <-resend:
				waiting = false
			case <-giveUp:
				return nil, fmt.Errorf("OpenRGB: %w", errTimeout)
			}
		}
	}
}

// command sends a packet that OpenRGB confirms.
func (c *Conn) command(device, id uint32, data []byte) error {
	reply, err := c.exchange(packet{device, id, data}, answer{true, device, id})
	if err != nil {
		return err
	}
	if status := binary.LittleEndian.Uint32(reply); status != 0 {
		return fmt.Errorf("OpenRGB refused the command (status %d)", status)
	}
	return nil
}

// request asks for data.
func (c *Conn) request(device, id uint32) ([]byte, error) {
	return c.exchange(packet{device, id, nil}, answer{false, device, id})
}

// Controllers lists all devices.
func (c *Conn) Controllers() ([]Controller, error) {
	data, err := c.request(0, pktControllerCount)
	if err != nil {
		return nil, err
	}
	ids := &reader{data: data}
	var controllers []Controller
	for n := ids.u32(); n > 0; n-- {
		id := ids.u32()
		if ids.failed {
			return nil, errMalformed
		}
		controller, err := c.Controller(id)
		if err != nil {
			return nil, err
		}
		controllers = append(controllers, controller)
	}
	return controllers, nil
}

// Controller returns the current state of one device.
func (c *Conn) Controller(id uint32) (Controller, error) {
	data, err := c.request(id, pktControllerData)
	if err != nil {
		return Controller{}, err
	}
	return parseController(id, data)
}

// Show makes a device show something. previous is what it shows now.
func (c *Conn) Show(id uint32, previous, look Look) error {
	// Effects of single zones would otherwise stay on top of the new look.
	for zone := range previous.Zones {
		if _, ok := look.Zones[zone]; !ok {
			if err := c.command(id, pktUpdateZoneMode, sized(appendU32(nil, uint32(zone), ^uint32(0)))); err != nil {
				return err
			}
		}
	}
	mode := appendMode(appendU32(nil, uint32(look.Index)), look.Mode)
	if err := c.command(id, pktUpdateMode, sized(mode)); err != nil {
		return err
	}
	if look.Mode.ColorMode == colorsPerLED {
		if err := c.command(id, pktUpdateLEDs, sized(appendColors(nil, look.Colors))); err != nil {
			return err
		}
	}
	for zone, z := range look.Zones {
		data := appendMode(appendU32(nil, uint32(zone), uint32(z.Index)), z.Mode)
		if err := c.command(id, pktUpdateZoneMode, sized(data)); err != nil {
			return err
		}
	}
	return nil
}

// ResizeZone tells OpenRGB how many LEDs are attached to a zone.
func (c *Conn) ResizeZone(id uint32, zone int, leds uint32) error {
	return c.command(id, pktResizeZone, appendU32(nil, uint32(zone), leds))
}

// SaveProfile stores what all devices show under a name.
func (c *Conn) SaveProfile(name string) error {
	return c.command(0, pktSaveProfile, append([]byte(name), 0))
}

// LoadProfile applies a profile that the user saved in OpenRGB.
func (c *Conn) LoadProfile(name string) error {
	if err := c.command(0, pktLoadProfile, append([]byte(name), 0)); err != nil {
		return err
	}
	// The server only changes its own records; the devices have to be told.
	controllers, err := c.Controllers()
	if err != nil {
		return err
	}
	var errs []error
	for _, controller := range controllers {
		if look, ok := controller.Current(); ok {
			errs = append(errs, c.Show(controller.ID, Look{}, look))
		}
	}
	return errors.Join(errs...)
}
