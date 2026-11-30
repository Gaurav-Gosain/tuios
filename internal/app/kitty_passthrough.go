package app

import (
	"fmt"
	"io"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/debuglog"
	"tuios.dev/vt"
)

func kittyPassthroughLog(format string, args ...any) {
	if !debuglog.Enabled() {
		return
	}
	f, err := debuglog.Open(debuglog.Path)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = fmt.Fprintf(f, "[%s] KITTY-PASSTHROUGH: %s\n", time.Now().Format("15:04:05.000"), fmt.Sprintf(format, args...))
}

type KittyPassthrough struct {
	// hostScreenErased says a frame erased the host's screen, so the next refresh
	// places every picture again. The frame writer sets it, off kp.mu: kp.mu is
	// held around writes to the host.
	hostScreenErased atomic.Bool

	mu      sync.Mutex
	enabled bool
	// replayWin is the window whose kept commands are being run again, and
	// replayX, replayY the cell the current one was given at. See
	// kitty_replay.go.
	replayWin        string
	replayX, replayY int
	// inlineGraphics indicates the host terminal is the browser client, whose
	// vendored webterm bundle carries a kitty overlay that renders placements
	// as absolutely-positioned DOM canvases. In this mode, file-based
	// transmissions (t=f, t=s) are read server-side and re-encoded as
	// direct (t=d) chunks because the browser cannot read local files.
	inlineGraphics bool
	// remoteClient is set when the host terminal is reached over the network
	// (SSH) and does not share the server's filesystem. See
	// KittyPassthroughOptions.RemoteClient.
	remoteClient bool
	// caps is the terminal this passthrough writes to, snapshotted when the
	// session was built. A server process holds one of these per connection,
	// so reading a package global here would decide one client's geometry and
	// animation support from another client's terminal. Never nil.
	caps    *HostCapabilities
	hostOut io.Writer
	hostMu  sync.Mutex // serializes writes to hostOut across render + async paths
	// hostScratch joins a multi-part sequence into one Write. Guarded by hostMu.
	hostScratch []byte
	// pacedUntilNanos is the wall time before which no further frame should be
	// sent, and writeInFlight says a write is happening now. Written under
	// hostMu, read from the VT callback without it, so both are atomic. See
	// hostBacklogged.
	pacedUntilNanos atomic.Int64
	writeInFlight   atomic.Bool

	placements map[string]map[placementKey]*PassthroughPlacement
	// placeIdx is the lookups over placements, per window. See
	// kitty_placement_keys.go.
	placeIdx   map[string]*placementIndex
	imageIDMap map[string]map[uint32]uint32 // maps (windowID, guestImageID) -> hostImageID
	// virtualImages holds the host ids this window has virtual placements for,
	// as (windowID -> set of hostImageID). A virtual placement is not a
	// placement tuios positions, so it is not in `placements` and the teardown
	// there misses it, exactly as it misses the remote-video images below.
	// This is what gets those images deleted when the window goes away.
	virtualImages map[string]map[uint32]bool
	// hostPlaceholders says the host draws kitty Unicode placeholder cells.
	// Without it a virtual placement is never sent: see declareVirtualPlacement.
	hostPlaceholders bool
	// freeLowIDs are released host ids below lowHostIDs, to be used again.
	freeLowIDs map[uint32]struct{}
	// occluderScratch is reused by every refresh pass. The windows drawn over
	// a pane are the same for all of that pane's images, and a refresh runs on
	// every frame a window is being dragged, so this is built once per window
	// per pass rather than once per image and never reallocated.
	occluderScratch []cellRect
	// regionScratch and sliceScratch are reused the same way: the clear region
	// of one image and the slices built from it, rebuilt every frame of a drag
	// and never reallocated.
	regionScratch []cellRect
	sliceScratch  []placementSlice
	nextHostID    uint32
	pendingOutput []byte
	// hostHeld is, for each window with graphics in pendingOutput, the
	// hostHeldSeq of its last addition. heldMark is the daemon's mark a held
	// window waits to report, and takenReport reports it. See
	// kitty_host_held.go.
	hostHeld    map[string]uint64
	hostHeldSeq uint64
	heldMark    map[string]uint64
	takenReport map[string]func(mark uint64)

	// syncProbes and held keep a guest's output inside an open synchronized
	// update aside until the update closes; see kitty_sync_hold.go.
	syncProbes map[string]func() (open bool, serial uint64)
	held       map[string]*heldUpdate
	heldBytes  int
	// heldFrames is the frame each window's held update consists of, when it
	// consists of one. See replaceHeldStreamFrame.
	heldFrames map[string]heldStreamFrame
	// renderPasses counts the passes that release held updates.
	renderPasses uint64
	// heldGeom is each window's tuios-owned geometry at the last refresh.
	heldGeom     map[string]paneGeom
	guestCapture bool
	captureStart int
	// syncHoldLimit and clock replace vt.SyncMaxHold and time.Now in tests.
	syncHoldLimit time.Duration
	clock         func() time.Time

	// lastFrameHash is the CRC32 of the last bitmap sent per (windowID,
	// hostImageID) remote video stream. A browser re-sends identical frames
	// while idle (only a cursor blink changes), so skipping an unchanged one
	// avoids a compress + base64 + ssh write for nothing. This is the biggest
	// idle-load and lag win. A CRC collision at worst holds one stale frame until the next
	// differing one, which for a video stream is a few milliseconds.
	lastFrameHash map[string]map[uint32]uint32

	// imagePixels is the pixel size a guest declared for each image it
	// transmitted, keyed by window and by the guest's own image id.
	//
	// A placement command carries no pixel dimensions: a=p says which image and
	// how many cells, and everything about how big that image is has to come
	// from the transmission that preceded it. Without it the only figure left
	// to divide by is the host's cell size, which assumes the guest drew one
	// cell's worth of pixels per cell. A guest that draws at any other scale
	// (a browser at a device pixel ratio above one is the ordinary case) then
	// has its source rectangle computed at the wrong scale, and the picture is
	// magnified by exactly the ratio between the two.
	//
	// Keyed by the guest's id rather than the host's because that is the id the
	// later a=p names, and it is known on every transmission path without
	// having to reproduce each path's id mapping.
	imagePixels map[string]map[uint32][2]int

	// frameHashMisses counts, per image, how many frames in a row have differed
	// from the one before them. A stream that never repeats itself gains nothing
	// from the comparison, so past a threshold it is only sampled; see
	// forwardFileFrameIsNew.
	frameHashMisses map[string]map[uint32]int

	// frameHashBuf is the scratch the frame comparison copies through. One
	// buffer for the life of the passthrough rather than one per frame: this
	// runs on every frame of every file-backed stream, and kp.mu is held
	// throughout, so there is only ever one reader of it.
	frameHashBuf []byte

	// overlayActive is true while a full-screen overlay (help, palette, etc.) is
	// showing. While set, self-placed remote video frames are dropped so a new
	// frame cannot redraw over the overlay; see SetOverlayActive.
	overlayActive bool

	// chromeOccluders are the rectangles of chrome drawn over every pane that
	// is not an opaque overlay, such as capture mode's hint strip and marquee.
	// Every image is cropped around them the way it is cropped around a higher
	// window; see SetChromeOccluders.
	chromeOccluders []cellRect

	// remoteVideo tracks self-placed remote video streams by (windowID ->
	// hostImageID -> state). These images are placed by the frame stream (a=T),
	// not by the normal placements map, but RefreshAllPlacements still needs
	// their geometry to follow a window drag/resize (re-emitting a=p from the
	// resident image, no re-transmit), to clear them when the pane leaves the
	// screen, and to re-show them after an overlay closes.
	remoteVideo map[string]map[uint32]*remoteVideoState

	// Async video frame writer. Video apps (mpv, youterm) send 30+ fps of
	// large image data. Processing synchronously inside the VT callback
	// blocks the bubbletea render loop and makes the entire UI unresponsive.
	// Instead we enqueue frames to this channel; a background goroutine
	// drains it and writes to hostOut. Channel capacity 1 means we always
	// keep at most one pending frame; newer frames replace older ones.
	asyncFrameCh chan asyncFrame

	// asyncStop ends asyncFrameWriter. A session that ends inside a long-lived
	// server has to give the goroutine back, and nothing closes asyncFrameCh
	// because the render path may still be sending to it.
	asyncStop     chan struct{}
	asyncStopOnce sync.Once
	// asyncStartOnce starts asyncFrameWriter on the first video frame. Most
	// clients never play video, so most never pay for the goroutine.
	asyncStartOnce sync.Once

	// frozenThisPass is scratch space for RefreshAllPlacements: the set of
	// windows whose placements are held untouched this pass because an
	// interactive resize is in progress. Reused across frames to avoid a
	// per-frame map allocation.
	frozenThisPass map[string]bool

	// Pending direct transmission data (for chunked transfers)
	pendingDirectData map[string]*pendingDirectTransmit // key: windowID

	// discardingChunks marks a window whose chunked transmission had a chunk
	// that was not base64. The chunks still to come belong to an image that
	// will never be whole, so they are dropped up to and including the final
	// one (m=0), rather than each reaching the host as the start of an image.
	discardingChunks map[string]bool // key: windowID

	// lastBitmap and directFrames back the damage path: the bitmap the host
	// currently holds for each image, and the transmission being assembled
	// before it is compared with that bitmap. See kitty_damage.go.
	lastBitmap   map[string]map[uint32]*bitmapCache
	directFrames map[string]*directFrame

	// kept is the last payload of each image, by window and host id, for a
	// screenshot to draw. keptBytes is what the payloads hold and keptSeq
	// orders them for eviction. virtualBoxes is the box each virtual
	// placement fills, by window, host id and placement id. See kitty_keep.go.
	kept         map[string]map[uint32]*keptImage
	keptBytes    int
	keptSeq      uint64
	virtualBoxes map[string]map[uint32]map[uint32]virtualBox

	// rawChunks marks a window whose transmit-only upload is passing through
	// in chunks, so the last chunk is not kept as if it were a whole image.
	rawChunks map[string]bool

	// Screen dimensions (updated by RefreshAllPlacements)
	screenWidth  int
	screenHeight int

	// resizeFreezeSize records, per window, the size a placement was last laid
	// out at while that window is being manipulated. It exists to suppress the
	// per-tick re-placement churn during an interactive resize; see
	// RefreshAllPlacements.
	resizeFreezeSize map[string][2]int
}

// pendingDirectTransmit holds accumulated data for chunked direct transmissions
type pendingDirectTransmit struct {
	Data         []byte
	Format       vt.KittyGraphicsFormat
	Compression  vt.KittyGraphicsCompression
	Width        int
	Height       int
	ImageID      uint32
	PlacementID  uint32
	Columns      int
	Rows         int
	SourceX      int
	SourceY      int
	SourceWidth  int
	SourceHeight int
	XOffset      int
	YOffset      int
	ZIndex       int32
	Virtual      bool
	CursorMove   int
	// AndPlace tracks whether the original chunk that created this pending
	// was a TransmitPlace (action T). Chafa sends first chunk as T (andPlace=true)
	// then subsequent chunks as t (andPlace=false). We track this so the final
	// chunk's PlacementResult is returned correctly for whitespace reservation.
	AndPlace bool
	// Position info from the first chunk (a=T command)
	WindowX int
	WindowY int
	// ContentCols/ContentRows are the cells the guest had been told it has when
	// the first chunk arrived, which is the box the bitmap being assembled was
	// drawn for.
	ContentCols    int
	ContentRows    int
	ContentOffsetX int
	ContentOffsetY int
	CursorX        int
	CursorY        int
	ScrollbackLen  int
	IsAltScreen    bool
}

// placementSlice is one rectangle of an image the host is told to draw, in
// screen cells, with the crop into the image that goes with it.
type placementSlice struct {
	HostX, HostY      int
	ClipTop, ClipLeft int
	ClipBottom        int
	Cols, Rows        int
}

type PassthroughPlacement struct {
	GuestImageID uint32
	HostImageID  uint32
	// PlacementID is the first of the host placement ids this record puts
	// up, one per slice. See kitty_placement_keys.go.
	PlacementID uint32
	// GuestPlacementID is the p= the guest gave, or 0.
	GuestPlacementID uint32
	// slot is this record's key beside its host image id. Zero is the
	// placement an upload makes itself.
	slot uint32
	// seq orders the records of a window, oldest first.
	seq uint64
	// sentAsIs says forwardPlace put this placement on the host whole, at
	// HostX and HostY in Cols by DisplayRows cells, and the refresh pass has
	// not looked at it yet.
	sentAsIs     bool
	WindowID     string
	GuestX       int
	AbsoluteLine int // Absolute line position (scrollbackLen + cursorY at placement time)
	HostX        int
	HostY        int
	Cols         int
	Rows         int // Original image rows (before any capping)
	DisplayRows  int // Capped rows for initial display
	// ImageCols is the image's own width in cells, BEFORE it was capped to the
	// pane. Cols is the capped one, and the two are not interchangeable: the
	// image's pixels were divided into ImageCols, so that is the number a
	// pixels-per-cell has to be derived from, and the difference between them
	// is exactly how much of the image does not fit and must be cropped away
	// rather than squeezed in. Rows is already the uncapped count (DisplayRows
	// is its capped twin), so there is no ImageRows to go with this.
	ImageCols int
	Hidden    bool // True when placement is completely out of view
	DataDirty bool // Image data was re-transmitted, so the placement must be re-sent
	// Native is an image drawn at its own pixels: the guest gave no cell box,
	// and its size or offset does not fill whole cells. See nativeScale.
	Native bool

	// Source clipping parameters (pixels), preserved for re-placement.
	SourceX      int
	SourceY      int
	SourceWidth  int
	SourceHeight int
	XOffset      int
	YOffset      int
	ZIndex       int32
	Virtual      bool

	// Image's NATIVE pixel dimensions as transmitted (from s/v params).
	// Used to derive an accurate pixels-per-cell for source-region cropping.
	// This is critical when client and daemon have different cell sizes (web
	// mode).
	ImagePixelWidth  int
	ImagePixelHeight int

	// Track which screen the image was placed on
	PlacedOnAltScreen bool // True if placed while alternate screen was active

	// Current clipping state (rows/cols to clip from each edge)
	ClipTop         int
	ClipBottom      int
	ClipLeft        int
	MaxShowable     int // Max rows that can be shown in current viewport
	MaxShowableCols int // Max cols that can be shown in current viewport

	// Slices are the rectangles of this image that are actually clear, in
	// screen cells. One placement can show one rectangle, so an image with a
	// window over its corner is drawn as two, and the host is sent one a=p per
	// slice. Empty means the whole image, which is what every path that sets
	// HostX/HostY directly produces.
	Slices []placementSlice
	// placedSlices is how many slices the host was last given, so the extras
	// can be deleted when the count falls.
	placedSlices int
}

// remoteVideoState is the geometry needed to re-place a self-placed video image
// with a=p (no re-transmit) when its window moves/resizes or an overlay closes.
//
// The desired on-screen geometry (hostX/hostY/showCols/showRows/hidden) is
// OWNED by RefreshAllPlacements: after the initial handoff it is the only
// writer, recomputing it from the live window layout every render pass. The
// async frame writer only reads it, at write time, so a queued frame always
// paints at the freshest position rather than the one current when it was
// enqueued (which trails the pointer during a drag).
type remoteVideoState struct {
	guestX, guestY int  // cursor position within the window at transmit time
	cols, rows     int  // full display size in cells (capped to the pane content)
	altScreen      bool // the screen the image was placed on
	// imgCols/imgRows are the image's OWN size in cells, before that cap. The
	// pixels below were divided into these, so these are what a fraction of the
	// image has to be measured against; cols/rows above are what fits, which is
	// a different number the moment the image is bigger than its pane.
	imgCols, imgRows int
	// Native pixel dimensions of the transmitted bitmap (s/v params), for
	// source-rect cropping when the visible cell area is clamped.
	pxWidth, pxHeight int
	// Desired host geometry, owned by RefreshAllPlacements (see above).
	hostX, hostY       int
	showCols, showRows int  // cell area clamped to the screen; 0 = full cols/rows
	hidden             bool // offscreen/occluded; frames are dropped while set
}

// showGeometry returns the desired placement rectangle for a self-placed video
// image: display cols/rows (clamped to the screen) and the source-rect crop in
// pixels (0,0 when no crop is needed). Callers must hold kp.mu.
func (st *remoteVideoState) showGeometry() (cols, rows, srcW, srcH int) {
	cols, rows = st.cols, st.rows
	if st.showCols > 0 && st.showCols < cols {
		cols = st.showCols
	}
	if st.showRows > 0 && st.showRows < rows {
		rows = st.showRows
	}
	// Measured against the image's own cell footprint, not against the capped
	// one. Capping is where a frame first stops fitting, and comparing with the
	// capped number cannot see that: an image wider than its pane has
	// cols == st.cols, so no crop was emitted and the whole bitmap was scaled
	// into the pane instead: a squeeze on one axis, which is a stretched
	// picture. The fraction shown is exact rather than a cell-size estimate,
	// because the pixel count and the cell count both came off the same
	// transmit.
	imgCols, imgRows := st.imgCols, st.imgRows
	if imgCols <= 0 {
		imgCols = st.cols
	}
	if imgRows <= 0 {
		imgRows = st.rows
	}
	if (cols < imgCols || rows < imgRows) && st.pxWidth > 0 && st.pxHeight > 0 &&
		imgCols > 0 && imgRows > 0 {
		srcW = st.pxWidth * cols / imgCols
		srcH = st.pxHeight * rows / imgRows
	}
	return cols, rows, srcW, srcH
}

// asyncFrame is one unit of work for the async frame writer: either a fully
// pre-built byte sequence (the browser-overlay path, position-independent) or a
// self-placed remote video job whose placement geometry is resolved at write
// time so a queued frame cannot paint at a position the window has left.
type asyncFrame struct {
	data []byte
	job  *remoteVideoJob
}

// remoteVideoJob carries a remote-terminal video frame's payload and transmit
// metadata. Placement geometry deliberately lives in remoteVideoState, not
// here: it is read under kp.mu when the frame is written.
type remoteVideoJob struct {
	windowID    string
	hostID      uint32
	format      vt.KittyGraphicsFormat
	compression vt.KittyGraphicsCompression
	width       int    // pixel width (s param)
	height      int    // pixel height (v param)
	encoded     string // base64 payload, encoded at enqueue time
}

type WindowPositionInfo struct {
	WindowX        int
	WindowY        int
	ContentOffsetX int
	ContentOffsetY int
	Width          int
	Height         int
	// ContentWidth/ContentHeight are the cells the guest has been told it has.
	// Every measurement of an image against its pane uses these rather than
	// Width and Height less the border allowance, because the guest draws to
	// what it was told and a bitmap can only match that. See
	// terminal.GeometrySnapshot.
	ContentWidth       int
	ContentHeight      int
	Visible            bool
	ScrollbackLen      int  // Total scrollback lines
	ScrollOffset       int  // Current scroll offset (0 = at bottom)
	IsBeingManipulated bool // True when window is being dragged/resized
	ScreenWidth        int  // Host terminal width
	ScreenHeight       int  // Host terminal height
	WindowZ            int  // Window z-index for occlusion detection
	IsAltScreen        bool // True when alternate screen is active (vim, less, etc.)
	// LayoutX/LayoutY/LayoutW/LayoutH are the screen cells the panes are laid
	// out in: the render area less the chrome the session reserves, which is
	// the sidebar rail's columns and the dock's rows.
	//
	// It is not the same box as the screen, and the difference is the whole
	// reason it is here. A pane is allowed to hang past this box (a floating
	// pane is only clamped far enough to keep a strip of it reachable), and
	// every cell tuios composes for such a pane still stops at the boundary,
	// because the rail and the dock are drawn over the pane layer. A kitty
	// placement is the one thing on screen tuios does not draw: the host paints
	// it over the finished frame, so unless the reserve reaches the placement
	// arithmetic the image runs straight over the rail.
	//
	// A zero W or H means the caller did not fill the box in, and the whole
	// screen is used instead.
	LayoutX int
	LayoutY int
	LayoutW int
	LayoutH int
}

// placementBoundsSlack stands in for a screen dimension the caller left unset,
// so an unbounded axis clamps nothing rather than clamping to zero.
const placementBoundsSlack = 1 << 30

// placementBounds is the half-open screen rectangle a placement may draw in:
// the pane layout box, further bounded by the screen itself.
func (info *WindowPositionInfo) placementBounds() (x0, y0, x1, y1 int) {
	x1, y1 = info.ScreenWidth, info.ScreenHeight
	if x1 <= 0 {
		x1 = placementBoundsSlack
	}
	if y1 <= 0 {
		y1 = placementBoundsSlack
	}
	if info.LayoutW > 0 {
		x0 = max(info.LayoutX, 0)
		x1 = min(x1, info.LayoutX+info.LayoutW)
	}
	if info.LayoutH > 0 {
		y0 = max(info.LayoutY, 0)
		y1 = min(y1, info.LayoutY+info.LayoutH)
	}
	return x0, y0, x1, y1
}

// KittyPassthroughOptions configures a KittyPassthrough instance.
type KittyPassthroughOptions struct {
	// ForceEnable skips capability detection and enables kitty graphics
	// unconditionally. Used in web mode where stdin isn't a real TTY so
	// GetHostCapabilities() can't detect kitty support, but the browser
	// terminal (xterm.js with kitty addon) supports it.
	ForceEnable bool
	// Output is the writer for kitty graphics APC sequences. If nil, the
	// passthrough opens /dev/tty (or falls back to os.Stdout). Web mode
	// should pass the sip session's PtySlave so graphics bytes flow through
	// the same PTY as bubbletea's text output to the browser. SSH mode passes
	// the ssh.Session so APC sequences reach the client's terminal.
	Output io.Writer
	// RemoteClient marks the host terminal as one reached over a network
	// (SSH), so it does not share the server's filesystem. File-medium kitty
	// transmissions (t=f/t=t/t=s) name a server-local path the client cannot
	// read, so they are re-encoded as direct (t=d) data. Unlike the browser's
	// inline-graphics mode this keeps native placement, clipping, and delete
	// behavior, which a real remote terminal still needs.
	RemoteClient bool
	// Caps is the terminal at the far end of this session. Nil falls back to
	// this process's own terminal, which is what a local attach wants.
	Caps *HostCapabilities
}

// NewKittyPassthroughWithOptions creates a passthrough with custom options.
func NewKittyPassthroughWithOptions(opts KittyPassthroughOptions) *KittyPassthrough {
	caps := opts.Caps
	if caps == nil {
		caps = GetHostCapabilities()
	}
	enabled := caps.KittyGraphics || opts.ForceEnable
	kittyPassthroughLog("NewKittyPassthrough: KittyGraphics=%v Force=%v TerminalName=%s", caps.KittyGraphics, opts.ForceEnable, caps.TerminalName)
	// Open /dev/tty once for the lifetime of the passthrough (avoids per-frame open/close)
	hostOut := opts.Output
	if hostOut == nil {
		hostOut = os.Stdout
		if tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0); err == nil {
			hostOut = tty
		}
		// Not through the PostRenderWriter, which counts its own writes for
		// a settle probe: count these here.
		hostOut = countWrites(hostOut)
	}

	kp := &KittyPassthrough{
		enabled:           enabled,
		inlineGraphics:    opts.ForceEnable,
		remoteClient:      opts.RemoteClient,
		caps:              caps,
		hostOut:           hostOut,
		placements:        make(map[string]map[placementKey]*PassthroughPlacement),
		imageIDMap:        make(map[string]map[uint32]uint32),
		virtualImages:     make(map[string]map[uint32]bool),
		remoteVideo:       make(map[string]map[uint32]*remoteVideoState),
		frameHashMisses:   make(map[string]map[uint32]int),
		imagePixels:       make(map[string]map[uint32][2]int),
		lastFrameHash:     make(map[string]map[uint32]uint32),
		nextHostID:        1,
		pendingDirectData: make(map[string]*pendingDirectTransmit),
		asyncFrameCh:      make(chan asyncFrame, 1),
		asyncStop:         make(chan struct{}),
		resizeFreezeSize:  make(map[string][2]int),
	}
	return kp
}

// hostCaps is the terminal this passthrough writes to. The constructor always
// fills the field; the fallback only covers a zero-value struct.
func (kp *KittyPassthrough) hostCaps() *HostCapabilities {
	if kp.caps != nil {
		return kp.caps
	}
	return GetHostCapabilities()
}

// scratchRetentionBytes is the largest reuse buffer worth keeping between
// writes.
//
// Reusing the buffer is what stops a video stream allocating a frame-sized one
// per frame, and every ordinary frame sits far below this. Past it the buffer
// is dropped instead, because reuse across the whole life of the process means
// one outsized write pins its own peak forever: a single burst of graphics left
// 107MB of scratch resident with nothing on screen.
const scratchRetentionBytes = 4 * 1024 * 1024

// releaseScratch empties a reuse buffer, and gives its memory back when it grew
// past what is worth carrying to the next write.
func releaseScratch(buf []byte) []byte {
	if cap(buf) > scratchRetentionBytes {
		return nil
	}
	return buf[:0]
}

// writeHostSequence writes parts to hostOut as one unit that is mutually
// exclusive with every other host write. Each *os.File.Write is only
// per-syscall atomic, so without a shared lock a multi-part DEC 2026
// syncBegin/data/syncEnd triple emitted from one goroutine can interleave
// with a triple from another, breaking the synchronized-update pairing and
// mixing two APC sequences. Every writer to kp.hostOut MUST funnel through
// here so that never happens.
//
// The parts are joined and handed over in one Write, because hostMu only
// orders the writers that take it and the renderer is not one of them. What
// orders those two is sharing one *os.File (see PostRenderWriter): the runtime
// locks it per Write, so a whole sequence handed over in one call is delivered
// whole. Emitting it as three writes (the sync brackets and the payload they
// wrap) would leave two seams a frame could be written into.
//
// Lock ordering: hostMu is the innermost host-output lock. Callers may hold
// kp.mu when they call this (kp.mu outer, hostMu inner); this method never
// acquires kp.mu, so there is no lock-order cycle and no deadlock.
func (kp *KittyPassthrough) writeHostSequence(parts ...[]byte) {
	if kp.hostOut == nil {
		return
	}
	kp.hostMu.Lock()
	defer kp.hostMu.Unlock()
	total := 0
	for _, part := range parts {
		total += len(part)
	}
	if total == 0 {
		return
	}
	// Reused across writes (it is only ever touched under hostMu) so a video
	// stream does not allocate a frame-sized buffer per frame.
	kp.hostScratch = append(kp.hostScratch[:0], parts[0]...)
	for _, part := range parts[1:] {
		kp.hostScratch = append(kp.hostScratch, part...)
	}
	started := time.Now()
	kp.writeInFlight.Store(true)
	// Through the writer's own door for output that is not a frame, when it
	// has one: a frame write runs the frame hook and counts as the renderer's
	// frame, and only this door follows a picture with the second write
	// kitty needs before it shows it (see pictureRepaint). A game whose
	// frames came one write each, with nothing after, was shown at half its
	// rate.
	if w, ok := kp.hostOut.(interface{ WriteOutside([]byte) }); ok {
		w.WriteOutside(kp.hostScratch)
	} else {
		_, _ = kp.hostOut.Write(kp.hostScratch)
	}
	kp.writeInFlight.Store(false)
	kp.hostScratch = releaseScratch(kp.hostScratch)
	// The host earns a rest as long as the write it just took. See
	// hostBacklogged.
	kp.chargePacing(time.Since(started))
}

const (
	// pacingHoldFactor is how many times its own duration a write holds the
	// next frame back, which is the same as saying graphics may use at most
	// one part in five of the host's write capacity. The other four are what
	// the render loop needs to stay responsive, and it is the render loop that
	// carries the user's keystrokes.
	//
	// It scales itself. A damage patch writes in a millisecond and is held for
	// four, which no frame rate notices; a whole 900 KB bitmap writes in thirty
	// and is held for a hundred and twenty, which is exactly the stream that
	// has to slow down.
	pacingHoldFactor = 4
	// minPacedCost is the cost below which work is free. A placement, a delete
	// or a small damage patch costs tens of microseconds and holding the next
	// frame back for a multiple of that would be noise, so nothing is charged
	// for it. Only work that a frame at 60fps would actually notice paces the
	// stream behind it.
	minPacedCost = time.Millisecond
	// maxPacingHold caps the hold so one pathological write cannot freeze a
	// stream for seconds.
	maxPacingHold = 250 * time.Millisecond
)

// hostBacklogged reports whether a frame sent right now would be piling onto a
// host that has not finished with the last one.
//
// It is the only backpressure signal there is. A pty write returns as soon as
// the kernel buffer takes the bytes, so a fast write says nothing, but a slow
// one says the buffer is full and the terminal is behind.
//
// Two things make it true. A write in flight is the exact case: whatever this
// frame adds goes behind it. Past that, each write holds the next frame back
// for a multiple of its own cost, so an expensive stream is throttled in
// proportion to how expensive it is. A fixed threshold was tried first and
// behaved badly in both directions: it does not decay, so one slow write
// suppressed every frame until some unrelated graphics write reset it.
func (kp *KittyPassthrough) hostBacklogged() bool {
	if kp.writeInFlight.Load() {
		return true
	}
	until := kp.pacedUntilNanos.Load()
	return until != 0 && time.Now().UnixNano() < until
}

// chargePacing books the cost of one piece of graphics work against the
// stream, holding the next frame back for a multiple of it.
//
// Both kinds of cost are charged here, because both are paid out of the same
// budget. The write is the obvious one. The other is the work of preparing a
// frame at all, reading it off disk and base64 encoding a megabyte, which
// happens inside the lock the render loop needs and so delays a keystroke
// exactly as a slow write would, while being invisible to any measurement of
// the write itself.
func (kp *KittyPassthrough) chargePacing(cost time.Duration) {
	if cost < minPacedCost {
		return
	}
	hold := min(cost*pacingHoldFactor, maxPacingHold)
	until := time.Now().Add(hold).UnixNano()
	for {
		prev := kp.pacedUntilNanos.Load()
		if prev >= until || kp.pacedUntilNanos.CompareAndSwap(prev, until) {
			return
		}
	}
}

// queueAsyncFrame hands a video frame to asyncFrameWriter, starting the writer
// on the first one. It reports false when a frame is already waiting, and the
// caller drops this one.
//
// A writer started after stopAsyncWriter returns at once, because asyncStop is
// already closed.
func (kp *KittyPassthrough) queueAsyncFrame(frame asyncFrame) bool {
	kp.asyncStartOnce.Do(func() { go kp.asyncFrameWriter() })
	select {
	case kp.asyncFrameCh <- frame:
		return true
	default:
		return false
	}
}

// asyncFrameWriter drains asyncFrameCh and writes video frames to hostOut
// in a background goroutine so the VT callback and render loop stay
// responsive during high-fps video playback. It returns once stopAsyncWriter
// has run; a frame still queued by then is dropped.
func (kp *KittyPassthrough) asyncFrameWriter() {
	for {
		var frame asyncFrame
		select {
		case <-kp.asyncStop:
			return
		case frame = <-kp.asyncFrameCh:
		}
		if kp.hostOut == nil {
			continue
		}
		// Contain a panic from the host write to this one frame. This goroutine
		// is spawned by us, not by bubbletea, so a panic here is recovered by
		// nothing: it would crash the entire process (every SSH session on the
		// server), not just the pane. A dropped video frame is the correct
		// degradation; the drain loop keeps running for the next one.
		kp.writeFrameSafely(frame)
	}
}

// stopAsyncWriter ends asyncFrameWriter. It is safe to call more than once, on a
// nil receiver, and on a value that never started a writer.
func (kp *KittyPassthrough) stopAsyncWriter() {
	if kp == nil || kp.asyncStop == nil {
		return
	}
	kp.asyncStopOnce.Do(func() { close(kp.asyncStop) })
}

// writeFrameSafely writes one async video frame, recovering from any panic so a
// single bad frame degrades to a drop instead of taking the process down.
func (kp *KittyPassthrough) writeFrameSafely(frame asyncFrame) {
	defer func() {
		if r := recover(); r != nil {
			kittyPassthroughLog("asyncFrameWriter: recovered panic writing frame: %v", r)
		}
	}()
	if frame.job != nil {
		kp.writeRemoteVideoFrame(frame.job)
		return
	}
	if len(frame.data) == 0 {
		return
	}
	kp.writeHostSequence(syncBegin, frame.data, syncEnd)
}

// writeRemoteVideoFrame writes one self-placed remote video frame. The
// placement geometry is read from remoteVideoState under kp.mu at WRITE time,
// not enqueue time, so a frame that sat in the channel while the window was
// dragged still paints on the pane's current content rectangle.
//
// After the write it re-reads the desired geometry: if RefreshAllPlacements
// moved the window while this frame was in flight, the render loop's a=p may
// have reached the host BEFORE this a=T (host writes are serialized but not
// ordered against the render flush), leaving the image at the stale position
// with no later correction. Emitting a follow-up a=p at the new geometry makes
// the two writers converge instead of fight.
func (kp *KittyPassthrough) writeRemoteVideoFrame(job *remoteVideoJob) {
	kp.mu.Lock()
	st := kp.remoteVideo[job.windowID][job.hostID]
	if st == nil || st.hidden || (kp.overlayActive && kp.remoteClient) {
		// The image is hidden (offscreen/occluded/overlay): drop the frame.
		// RefreshAllPlacements re-shows the resident image when it becomes
		// visible again, and the next frame after that paints fresh pixels.
		kp.mu.Unlock()
		return
	}
	x, y := st.hostX, st.hostY
	cols, rows, srcW, srcH := st.showGeometry()
	kp.mu.Unlock()

	frame := buildPlacedFrame(job, x, y, cols, rows, srcW, srcH)
	kp.writeHostSequence(syncBegin, frame, syncEnd)

	kp.mu.Lock()
	st = kp.remoteVideo[job.windowID][job.hostID]
	if st == nil || st.hidden || (kp.overlayActive && kp.remoteClient) {
		kp.mu.Unlock()
		return
	}
	nx, ny := st.hostX, st.hostY
	ncols, nrows, nsrcW, nsrcH := st.showGeometry()
	if nx == x && ny == y && ncols == cols && nrows == rows && nsrcW == srcW && nsrcH == srcH {
		kp.mu.Unlock()
		return
	}
	fix := buildVideoReplace(job.hostID, st)
	kp.mu.Unlock()
	kp.writeHostSequence(syncBegin, fix, syncEnd)
}

// WriteToHost writes graphics data directly to the host terminal,
// wrapped in synchronized update sequences to prevent tearing.
func (kp *KittyPassthrough) WriteToHost(data []byte) {
	if kp.hostOut == nil || len(data) == 0 {
		return
	}
	kp.writeHostSequence(syncBegin, data, syncEnd)
}

// getOrAllocateHostID returns the host image ID for a given (windowID, guestImageID) pair.
// If no mapping exists, it allocates a new host ID and stores the mapping.
func (kp *KittyPassthrough) getOrAllocateHostID(windowID string, guestImageID uint32) uint32 {
	if kp.imageIDMap[windowID] == nil {
		kp.imageIDMap[windowID] = make(map[uint32]uint32)
	}
	if hostID, ok := kp.imageIDMap[windowID][guestImageID]; ok {
		return hostID
	}
	hostID := kp.allocateHostID()
	kp.imageIDMap[windowID][guestImageID] = hostID
	kittyPassthroughLog("getOrAllocateHostID: windowID=%s, guestID=%d -> hostID=%d", windowID[:min(8, len(windowID))], guestImageID, hostID)
	return hostID
}

func (kp *KittyPassthrough) IsEnabled() bool {
	kp.mu.Lock()
	defer kp.mu.Unlock()
	return kp.enabled
}

func (kp *KittyPassthrough) FlushPending() []byte {
	kp.mu.Lock()
	defer kp.mu.Unlock()
	return kp.takePending()
}

// flushPendingHeld is FlushPending, with the hostHeldSeq the data covers, for
// writePending.
func (kp *KittyPassthrough) flushPendingHeld() ([]byte, uint64) {
	kp.mu.Lock()
	defer kp.mu.Unlock()
	return kp.takePending(), kp.hostHeldSeq
}

// Synchronized output mode 2026 (supported by Kitty, Ghostty, WezTerm, etc.)
// This prevents screen tearing by telling the terminal to buffer output
// until the end sequence is received.
var (
	syncBegin = []byte("\x1b[?2026h") // Begin Synchronized Update
	syncEnd   = []byte("\x1b[?2026l") // End Synchronized Update
)

// maxPassthroughTransmitBytes caps the accumulated chunk data for a single
// direct passthrough transmission, mirroring the internal handler's limit.
const maxPassthroughTransmitBytes = 64 * 1024 * 1024

// maxPendingGraphicsBytes caps the graphics queued for the host but not yet
// drained by the render loop.
//
// Nothing else bounded it. The drop path for a backlogged host only covers a
// reused stream, which an auto-assigned image id never is, so a guest animating
// faster than the loop runs queued a whole bitmap per frame for as long as it
// kept going, and a client that went away stopped draining altogether. Two
// minutes of chafa on a gif reached 7GB.
//
// The test runs before the append, never against it, so an empty queue still
// takes an image of any size and this only ever refuses to pile a second one on
// top. A few frames of headroom is all the render loop needs; a guest further
// behind than that is one whose older frames are already superseded.
const maxPendingGraphicsBytes = 8 * 1024 * 1024

// pendingGraphicsFull reports whether the queue for the host has grown past
// what the render loop is keeping up with. Callers hold kp.mu.
func (kp *KittyPassthrough) pendingGraphicsFull() bool {
	return kp.pendingGraphicsBytes() > maxPendingGraphicsBytes
}

// flushToHost writes any pending output immediately to the host terminal,
// wrapped in synchronized update sequences to prevent tearing/flickering.
// Must be called while kp.mu is already held; the host write funnels through
// writeHostSequence, which takes hostMu (kp.mu outer, hostMu inner).
//
// A guest's open synchronized update stays held; see kitty_sync_hold.go.
func (kp *KittyPassthrough) flushToHost() {
	if kp.hostOut == nil {
		return
	}
	kp.releaseDueHeld(false)
	if len(kp.pendingOutput) == 0 {
		return
	}
	taken := kp.hostHeldSeq
	kp.writeHostSequence(syncBegin, kp.pendingOutput, syncEnd)
	kp.pendingOutput = releaseScratch(kp.pendingOutput)
	kp.captureStart = 0
	kp.releaseHostHeld(taken)
}

// HasQueued reports whether commands wait for the next frame to be written
// to the host.
func (kp *KittyPassthrough) HasQueued() bool {
	kp.mu.Lock()
	defer kp.mu.Unlock()
	return kp.pendingGraphicsBytes() > 0
}

// pendingGraphicsBytes is what is queued for the host, held updates included.
// Callers hold kp.mu.
func (kp *KittyPassthrough) pendingGraphicsBytes() int {
	return len(kp.pendingOutput) + kp.heldBytes
}

// releaseHostID frees a host id whose guest mapping is gone, which happens
// when its window closes. The host is told to drop the image and its
// placements (d=I), and the window stops counting it as a placeholder image.
//
// An id below lowHostIDs goes back for reuse. A placeholder cell names an id
// that fits in one with a 256-colour index, which a 256-colour host keeps
// intact, and counting ids only upward would use that range up.
func (kp *KittyPassthrough) releaseHostID(windowID string, hostID uint32) {
	if hostID == 0 {
		return
	}
	kp.pendingOutput = fmt.Appendf(kp.pendingOutput, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", hostID)
	delete(kp.virtualImages[windowID], hostID)
	kp.forgetKept(windowID, hostID)
	if hostID < lowHostIDs {
		if kp.freeLowIDs == nil {
			kp.freeLowIDs = make(map[uint32]struct{})
		}
		kp.freeLowIDs[hostID] = struct{}{}
	}
}

// SetHostPlaceholders records whether the host draws kitty Unicode placeholder
// cells. See placeholdersEnabled.
func (kp *KittyPassthrough) SetHostPlaceholders(on bool) {
	if kp == nil {
		return
	}
	kp.mu.Lock()
	defer kp.mu.Unlock()
	kp.hostPlaceholders = on
}

// HostImageID reports the id the host knows a window's guest image by.
func (kp *KittyPassthrough) HostImageID(windowID string, guestID uint32) (uint32, bool) {
	kp.mu.Lock()
	defer kp.mu.Unlock()
	hostID, ok := kp.imageIDMap[windowID][guestID]
	return hostID, ok
}

// placeholderImageIDLimit caps the ids one window may name in placeholder
// cells before transmitting them. Each costs a map entry, and a pane can print
// a cell in any colour, so past this many the cells are left as written.
const placeholderImageIDLimit = 4096

// HostImageIDForPlaceholder is the id a placeholder cell is rewritten with.
// An image not transmitted yet gets its host id now: the protocol lets the
// cells be printed before the image, and a cell is rewritten once, as it is
// stored.
func (kp *KittyPassthrough) HostImageIDForPlaceholder(windowID string, guestID uint32) (uint32, bool) {
	kp.mu.Lock()
	defer kp.mu.Unlock()
	if hostID, ok := kp.imageIDMap[windowID][guestID]; ok {
		return hostID, true
	}
	if guestID == 0 || len(kp.imageIDMap[windowID]) >= placeholderImageIDLimit {
		return 0, false
	}
	return kp.getOrAllocateHostID(windowID, guestID), true
}

// lowHostIDs is the range of host ids a placeholder cell can name with a
// 256-colour index. See releaseHostID.
const lowHostIDs = 256

func (kp *KittyPassthrough) allocateHostID() uint32 {
	// A freed id below lowHostIDs is used again before a new one is counted
	// out, lowest first.
	if len(kp.freeLowIDs) > 0 {
		id := uint32(lowHostIDs)
		for free := range kp.freeLowIDs {
			id = min(id, free)
		}
		delete(kp.freeLowIDs, id)
		return id
	}
	id := kp.nextHostID
	kp.nextHostID++
	if kp.nextHostID == 0 {
		kp.nextHostID = 1
	}
	return id
}

// calculateImageCells returns the number of cells the image occupies. A guest
// that states both c= and r= is not second-guessed. One that states a single
// dimension asks the host to fit the other one, keeping the aspect of the
// source rectangle (the whole picture unless x, y, w and h crop it), as kitty
// does. One that states neither gets the picture's pixel size in cells, which
// the caller supplies: from s= and v=, a PNG header, or the placement record.
//
// Every number here comes from the guest, so none of them is trusted: a
// negative one counts as unstated, and the box is held to maxBoxCells a side.
func (kp *KittyPassthrough) calculateImageCells(cmd *vt.KittyCommand) (rows, cols int) {
	rows, cols = clampCells(cmd.Rows), clampCells(cmd.Columns)
	if rows > 0 && cols > 0 {
		return rows, cols
	}

	caps := kp.hostCaps()
	kittyPassthroughLog("calculateImageCells: imgPixels=(%d,%d), cmdRC=(%d,%d), cellSize=(%d,%d)",
		cmd.Width, cmd.Height, cmd.Columns, cmd.Rows, caps.CellWidth, caps.CellHeight)
	if caps.CellWidth > 0 && caps.CellHeight > 0 {
		srcW := sourceSpan(cmd.Width, cmd.SourceX, cmd.SourceWidth)
		srcH := sourceSpan(cmd.Height, cmd.SourceY, cmd.SourceHeight)
		// One dimension fixed: apply the source's aspect to the fixed span, then
		// count the cells it takes.
		switch {
		case cols > 0 && srcW > 0 && srcH > 0:
			rows = fitCells(float64(cols)*float64(caps.CellWidth)*float64(srcH),
				float64(srcW)*float64(caps.CellHeight))
		case rows > 0 && srcW > 0 && srcH > 0:
			cols = fitCells(float64(rows)*float64(caps.CellHeight)*float64(srcW),
				float64(srcH)*float64(caps.CellWidth))
		default:
			// An offset moves the image inside its first cell, so the cells it
			// touches count from there.
			if rows == 0 {
				rows = fitCells(float64(cmd.Height+max(cmd.YOffset, 0)), float64(caps.CellHeight))
			}
			if cols == 0 {
				cols = fitCells(float64(cmd.Width+max(cmd.XOffset, 0)), float64(caps.CellWidth))
			}
		}
	}

	kittyPassthroughLog("calculateImageCells: result rows=%d, cols=%d", rows, cols)
	return rows, cols
}

// nativeScale reports whether an image must be placed with no cell box. tuios
// keeps a box of whole cells for its clipping, and a box tells the host to scale
// the image to fill it. An image of 130x60 pixels in cells of 16x34 is drawn 144x68.
// A browser that draws a page from such patches shows seams.
//
// Such a guest says so: it places an image at a pixel offset, or stacks it on a
// layer. An image with neither keeps its box, which programs that send one picture
// at the cursor have always had. So do the images of a browser client, whose
// overlay works in cells, and an image that fills whole cells from a cell's corner,
// where the box is its own size.
func (kp *KittyPassthrough) nativeScale(cmd *vt.KittyCommand) bool {
	if kp.inlineGraphics || cmd.Columns > 0 || cmd.Rows > 0 {
		return false
	}
	if cmd.XOffset <= 0 && cmd.YOffset <= 0 && cmd.ZIndex == 0 {
		return false
	}
	caps := kp.hostCaps()
	if caps.CellWidth <= 0 || caps.CellHeight <= 0 {
		return false
	}
	w := sourceSpan(cmd.Width, cmd.SourceX, cmd.SourceWidth)
	h := sourceSpan(cmd.Height, cmd.SourceY, cmd.SourceHeight)
	if w <= 0 || h <= 0 {
		return false
	}
	return cmd.XOffset > 0 || cmd.YOffset > 0 || w%caps.CellWidth != 0 || h%caps.CellHeight != 0
}

// maxBoxCells bounds each side of a placement's box. No screen comes near it,
// and it keeps a guest's c=, r=, s= or v= from overflowing an int.
const maxBoxCells = 1 << 16

// clampCells is a guest's cell count held to [0, maxBoxCells].
func clampCells(n int) int {
	return min(max(n, 0), maxBoxCells)
}

// fitCells is pixels/cell rounded up, since a partial cell is a cell, and held
// to [0, maxBoxCells]. It works in floats so no product of guest numbers can
// overflow or reach a division by zero.
func fitCells(pixels, cell float64) int {
	if pixels <= 0 || cell <= 0 {
		return 0
	}
	return int(min(math.Ceil(pixels/cell), maxBoxCells))
}

// sourceSpan is how many pixels of one axis a source rectangle shows: span
// when the guest gives it, otherwise the rest of the picture past off. It is
// cut to the picture when the picture's size is known, as kitty shows only
// the part of the rectangle inside the picture.
func sourceSpan(full, off, span int) int {
	off = max(off, 0)
	if full > 0 {
		rest := max(full-off, 0)
		if span <= 0 || span > rest {
			return rest
		}
	}
	return max(span, 0)
}
