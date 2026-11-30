package app

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"math"
	"os"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/debuglog"
	"github.com/Gaurav-Gosain/tuios/internal/kittyshm"
	"tuios.dev/vt"
)

// zlibCompress returns the zlib-compressed form of data, or nil on error. Used
// to shrink remote-terminal image frames before base64; kitty decodes o=z.
func zlibCompress(data []byte) []byte {
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		_ = zw.Close()
		return nil
	}
	if err := zw.Close(); err != nil {
		return nil
	}
	return buf.Bytes()
}

// paneContentCells is the pane rectangle less the border cells the pane draws
// for itself, which is the box its guest was told it has.
//
// The allowance has to come from the pane rather than be assumed, because half
// the time there is none. A pane under shared borders draws no box: the divider
// the user sees between it and its neighbour is an overlay painted in a column
// the layout holds outside both rectangles, so the whole rectangle is guest
// content and BorderOffset is 0. Charging it two columns anyway capped a
// full-pane image at two columns narrower than the pane, and kitty then scaled
// a frame rendered for the full width down into that, squeezing the right-hand
// side of the page. The refresh pass cannot undo it: its own clamp only ever
// narrows what the transmit recorded.
// It takes the announced content size when there is one, and falls back to the
// rectangle less the border allowance only for a window that has never told its
// guest anything. The announced size is the stronger answer for the same reason
// the whole function exists: it is the size the image in that pane was drawn
// for, and the rectangle is only a prediction of it.
func paneContentCells(info *WindowPositionInfo) (int, int) {
	if info.ContentWidth > 0 && info.ContentHeight > 0 {
		return info.ContentWidth, info.ContentHeight
	}
	return info.Width - 2*info.ContentOffsetX, info.Height - 2*info.ContentOffsetY
}

// PlacementResult contains info about an image placement for cursor positioning
type PlacementResult struct {
	Rows       int // Number of rows the image occupies
	Cols       int // Number of columns the image occupies
	CursorMove int // C parameter: 0=move cursor (default), 1=don't move
}

func (kp *KittyPassthrough) ForwardCommand(
	cmd *vt.KittyCommand,
	rawData []byte,
	windowID string,
	windowX, windowY int,
	contentCols, contentRows int,
	contentOffsetX, contentOffsetY int,
	cursorX, cursorY int,
	scrollbackLen int,
	isAltScreen bool,
	ptyInput func([]byte),
) *PlacementResult {
	kp.mu.Lock()
	defer kp.mu.Unlock()

	if debuglog.Enabled() {
		log.Printf("[KP] ForwardCommand action=%c enabled=%v inline=%v imageID=%d more=%v dataLen=%d",
			cmd.Action, kp.enabled, kp.inlineGraphics, cmd.ImageID, cmd.More, len(cmd.Data))
	}
	// What this command queues is held while the guest is inside a
	// synchronized update; see kitty_sync_hold.go.
	kp.beginGuestCapture()
	defer kp.endGuestCapture(windowID)
	// What this command adds for the host holds the pane until the host has
	// taken it. See kitty_host_held.go.
	queuedBefore := kp.pendingGraphicsBytes()
	defer func() {
		if kp.pendingGraphicsBytes() > queuedBefore {
			kp.noteHostHeld(windowID)
		}
	}()

	kittyPassthroughLog("ForwardCommand: action=%c, enabled=%v, imageID=%d, windowID=%s, win=(%d,%d), size=(%d,%d), cursor=(%d,%d), scrollback=%d, altScreen=%v",
		cmd.Action, kp.enabled, cmd.ImageID, windowID[:min(8, len(windowID))], windowX, windowY, contentCols, contentRows, cursorX, cursorY, scrollbackLen, isAltScreen)

	// Detect and discard echoed responses to prevent feedback loops.
	// Responses have format "i=N;OK" or "i=N;ERROR_MSG" or just "OK"/"ERROR_MSG"
	// When parsed, they appear as transmit commands with Data="OK" or error message.
	// Real transmit commands have binary/base64 image data, not status strings.
	if cmd.Action == vt.KittyActionTransmit && len(cmd.RawPayload) > 0 && vt.IsKittyEchoedResponse(cmd) {
		kittyPassthroughLog("ForwardCommand: DISCARDING echoed response: %q", cmd.RawPayload)
		return nil
	}

	if !kp.enabled {
		kittyPassthroughLog("ForwardCommand: DISABLED, returning early")
		return nil
	}

	// A payload that is not base64 is no image. The emulator has already
	// answered the guest with EINVAL; what is left here is to forget the
	// transmission this chunk belonged to, so the chunks before it are not
	// drawn as a truncated image and the next transmission does not start
	// with them. Nothing reaches the host.
	isTransmit := cmd.Action == vt.KittyActionTransmit || cmd.Action == vt.KittyActionTransmitPlace
	if cmd.PayloadErr != nil {
		kittyPassthroughLog("ForwardCommand: dropping action=%c with an undecodable payload: %v", cmd.Action, cmd.PayloadErr)
		delete(kp.pendingDirectData, windowID)
		delete(kp.directFrames, windowID)
		if isTransmit && cmd.More {
			if kp.discardingChunks == nil {
				kp.discardingChunks = make(map[string]bool)
			}
			kp.discardingChunks[windowID] = true
		}
		return nil
	}
	if isTransmit && kp.discardingChunks[windowID] {
		if !cmd.More {
			delete(kp.discardingChunks, windowID)
		}
		kittyPassthroughLog("ForwardCommand: dropping a chunk of a transmission that already failed")
		return nil
	}

	// A guest that names its images by number (I=) is keyed by id from here
	// on, like every other guest.
	rawData, ok := kp.resolveImageNumber(cmd, rawData, windowID)
	if !ok {
		kittyPassthroughLog("ForwardCommand: dropping action=%c naming image number %d, which no image was sent under", cmd.Action, cmd.ImageNumber)
		return nil
	}

	// Remember what size the guest says this image is, on whichever path the
	// bytes take. Only the first chunk of a chunked transmission carries s= and
	// v=, and a continuation must not overwrite them with zero, so this records
	// only a command that states both. Image id 0 is kitty's auto-assign
	// sentinel and names nothing a later a=p could ask for.
	if cmd.Action == vt.KittyActionTransmit || cmd.Action == vt.KittyActionTransmitPlace {
		w, h := cmd.Width, cmd.Height
		// A PNG carries its own size, so f=100 usually comes without s= and
		// v=. Read it from the IHDR at the head of the first chunk; only a
		// first chunk states f=, a continuation leaves it at the default.
		if (w <= 0 || h <= 0) && cmd.Format == vt.KittyFormatPNG && cmd.Medium == vt.KittyMediumDirect {
			if pw, ph, ok := pngSize(cmd.Data, cmd.Compression == vt.KittyCompressionZlib); ok {
				w, h = pw, ph
			}
		}
		kp.rememberImagePixels(windowID, cmd.ImageID, w, h)
	}

	switch cmd.Action {
	case vt.KittyActionQuery:
		kittyPassthroughLog("ForwardCommand: handling QUERY")
		kp.forwardQuery(cmd, rawData, ptyInput)

	case vt.KittyActionTransmit:
		kittyPassthroughLog("ForwardCommand: handling TRANSMIT, more=%v", cmd.More)
		result := kp.forwardTransmit(cmd, rawData, windowID, false, 0, 0, 0, 0, 0, 0, 0, 0, 0, isAltScreen)
		if result != nil {
			return result
		}
	case vt.KittyActionTransmitPlace:
		kittyPassthroughLog("ForwardCommand: handling TRANSMIT+PLACE, more=%v", cmd.More)
		isFileBased := cmd.Medium == vt.KittyMediumSharedMemory || cmd.Medium == vt.KittyMediumTempFile || cmd.Medium == vt.KittyMediumFile
		result := kp.forwardTransmit(cmd, rawData, windowID, true, windowX, windowY, contentCols, contentRows, contentOffsetX, contentOffsetY, cursorX, cursorY, scrollbackLen, isAltScreen)
		// Return PlacementResult from direct transmit if available
		if result != nil {
			return result
		}
		// A virtual placement reserves no rows: the application prints
		// the cells the image occupies.
		if cmd.Virtual {
			break
		}
		// On the final chunk (m=0), return image dimensions so the guest
		// terminal reserves whitespace for the image. This applies to BOTH
		// file-based AND direct transmissions (chafa uses direct with chunks).
		if !cmd.More {
			imgRows, imgCols := kp.calculateImageCells(cmd)
			// For direct mode where the final chunk doesn't have s/v params,
			// look up the stored placement from the first chunk.
			if imgRows == 0 && imgCols == 0 && !isFileBased {
				if placements := kp.placements[windowID]; placements != nil {
					for _, p := range placements {
						if p.Hidden {
							imgRows = p.Rows
							imgCols = p.Cols
							break
						}
					}
				}
			}
			if imgRows > 0 || imgCols > 0 {
				return &PlacementResult{Rows: imgRows, Cols: imgCols, CursorMove: cmd.CursorMove}
			}
		}

	case vt.KittyActionPlace:
		kittyPassthroughLog("ForwardCommand: handling PLACE")
		kp.forwardPlace(cmd, windowID, windowX, windowY, contentCols, contentRows, contentOffsetX, contentOffsetY, cursorX, cursorY, scrollbackLen, isAltScreen)
		// Return ORIGINAL image dimensions for whitespace reservation.
		//
		// Not for a virtual placement. The reservation exists because an image
		// placed at the cursor covers rows the guest does not know about, so
		// tuios opens them; an application using Unicode placeholders prints
		// the cells the image occupies itself, and reserving rows on its
		// behalf would push its own output down by the height of every image
		// on the page.
		if cmd.Virtual {
			break
		}
		imgRows, imgCols := kp.calculateImageCells(cmd)
		if imgRows > 0 || imgCols > 0 {
			return &PlacementResult{Rows: imgRows, Cols: imgCols, CursorMove: cmd.CursorMove}
		}

	case vt.KittyActionDelete:
		kittyPassthroughLog("ForwardCommand: handling DELETE, d=%c, imageID=%d", cmd.Delete, cmd.ImageID)
		kp.forwardDelete(cmd, windowID)

	case vt.KittyActionFrame, vt.KittyActionAnimation, vt.KittyActionCompose:
		kittyPassthroughLog("ForwardCommand: handling ANIMATION action=%c", cmd.Action)
		kp.forwardAnimation(cmd, rawData, windowID, ptyInput)

	default:
		kittyPassthroughLog("ForwardCommand: UNKNOWN action %c", cmd.Action)
	}

	return nil
}

// forwardQuery answers a guest's a=q capability probe.
//
// The answer has to be honest about the transmission medium, not just about
// graphics in general. kitten icat opens with three probes (direct, temp file
// and shared memory) and commits to whichever medium comes back OK. Answering
// OK to all three makes it pick a file medium and send us a path, which we
// forward to the host; a host that does not share our filesystem (sip's
// browser client) drops it silently and no image is ever drawn. Reporting file
// media unsupported when the host cannot read files makes the guest stream the
// bytes instead, which passes through cleanly.
func (kp *KittyPassthrough) forwardQuery(cmd *vt.KittyCommand, _ []byte, ptyInput func([]byte)) {
	if ptyInput == nil {
		kittyPassthroughLog("forwardQuery: NOT sending response, no ptyInput")
		return
	}

	ok := true
	errMsg := ""
	switch {
	case cmd.Medium.IsFile() && !kp.hostReadsFiles():
		ok = false
		errMsg = "ENOTSUPPORTED:host terminal cannot read files from this machine"
	case cmd.Medium == vt.KittyMediumSharedMemory && !kittyShmReadable():
		// tuios cannot read the object here, so the frame depends on the host
		// reading it. The daemon refuses this medium there for the same reason;
		// see kittyQueryResponse in internal/session. A temporary file works on
		// every path.
		ok = false
		errMsg = "ENOTSUPPORTED:shared memory is not supported here"
	}

	// Quiet mode: q=1 suppresses successes, q=2 suppresses everything. An
	// error still has to reach a guest that asked for q=1, or it waits out its
	// timeout instead of moving on to the next medium.
	if cmd.Quiet >= 2 || (cmd.Quiet >= 1 && ok) {
		kittyPassthroughLog("forwardQuery: suppressed by quiet=%d (ok=%v)", cmd.Quiet, ok)
		return
	}

	response := vt.BuildKittyResponse(ok, cmd.ImageID, errMsg)
	kittyPassthroughLog("forwardQuery: imageID=%d medium=%c ok=%v response=%q", cmd.ImageID, cmd.Medium, ok, response)
	ptyInput(response)
}

// hostReadsFiles reports whether a file path forwarded to the host terminal
// will actually resolve there. False for a browser client, whose only view of
// an image is the bytes we send it.
func (kp *KittyPassthrough) hostReadsFiles() bool {
	if kp.inlineGraphics || kp.remoteClient {
		return false
	}
	return kp.hostCaps().KittyFileTransfer
}

func (kp *KittyPassthrough) forwardTransmit(cmd *vt.KittyCommand, rawData []byte, windowID string, andPlace bool, windowX, windowY, contentCols, contentRows, contentOffsetX, contentOffsetY, cursorX, cursorY, scrollbackLen int, isAltScreen bool) *PlacementResult {
	if cmd.Medium == vt.KittyMediumSharedMemory || cmd.Medium == vt.KittyMediumTempFile || cmd.Medium == vt.KittyMediumFile {
		kp.forwardFileTransmit(cmd, windowID, andPlace, windowX, windowY, contentCols, contentRows, contentOffsetX, contentOffsetY, cursorX, cursorY, scrollbackLen, isAltScreen)
		// Don't flush immediately. Accumulate in pendingOutput.
		// Flushed during render cycle (GetKittyGraphicsCmd) so graphics
		// and text arrive in the same frame, preventing tearing.
		return nil
	}

	hasPendingData := kp.pendingDirectData[windowID] != nil
	if !andPlace && !hasPendingData {
		// Passed through as the guest wrote it, except for the image id. The
		// host has one id namespace for every pane, and the ids tuios
		// allocates start at 1, where guests start too: forwarded as is, a
		// transmit-only image from one pane landed on another pane's host id
		// and replaced its picture. The id is translated like every other
		// path translates it, and the payload stays byte-identical.
		hostID := uint32(0)
		if cmd.ImageID != 0 {
			hostID = kp.getOrAllocateHostID(windowID, cmd.ImageID)
			rawData = rewriteKittyImageID(rawData, hostID)
		}
		if kp.absorbDirectFrame(cmd, rawData, windowID, hostID) {
			return nil
		}
		// A new upload is dropped whole while the host is this far behind,
		// as forwardTransmit drops a bitmap below. The render loop drains
		// pendingOutput, and two panes on another machine streaming images
		// this way queued them faster than it ran: the client passed 7GB. A
		// chunk of an upload already passing through is never cut, since the
		// host would finish a different image with it. The chunks still to
		// come are dropped up to and including the final one.
		if !kp.rawChunks[windowID] && kp.pendingGraphicsFull() {
			if cmd.More {
				if kp.discardingChunks == nil {
					kp.discardingChunks = make(map[string]bool)
				}
				kp.discardingChunks[windowID] = true
			}
			if hostID != 0 {
				kp.forgetKept(windowID, hostID)
			}
			kittyPassthroughLog("forwardTransmit: dropping an upload, %d bytes already queued", len(kp.pendingOutput))
			return nil
		}
		// Kept for a screenshot when it is whole in this one command. The
		// last chunk of a chunked upload carries only its own part.
		switch {
		case cmd.More:
			if kp.rawChunks == nil {
				kp.rawChunks = make(map[string]bool)
			}
			kp.rawChunks[windowID] = true
			if hostID != 0 {
				kp.forgetKept(windowID, hostID)
			}
		case kp.rawChunks[windowID]:
			delete(kp.rawChunks, windowID)
		default:
			kp.keepImage(windowID, hostID, keptFromCommand(cmd, cmd.Data))
		}
		// Pass through raw (already has framing)
		kp.pendingOutput = append(kp.pendingOutput, rawData...)
		return nil
	}

	// v0.6.0-style direct transmit: accumulate raw decoded bytes across chunks,
	// then on the final chunk re-encode and emit as properly-formatted kitty
	// APC chunks of our own. This avoids the mess of trying to splice chafa's
	// non-standard chunk format (params-only first chunk + data-only continuations).

	// Get or create pending transmission state
	pending := kp.pendingDirectData[windowID]
	if pending == nil {
		pending = &pendingDirectTransmit{
			Format:         cmd.Format,
			Compression:    cmd.Compression,
			Width:          cmd.Width,
			Height:         cmd.Height,
			ImageID:        cmd.ImageID,
			PlacementID:    cmd.PlacementID,
			Columns:        cmd.Columns,
			Rows:           cmd.Rows,
			SourceX:        cmd.SourceX,
			SourceY:        cmd.SourceY,
			SourceWidth:    cmd.SourceWidth,
			SourceHeight:   cmd.SourceHeight,
			XOffset:        cmd.XOffset,
			YOffset:        cmd.YOffset,
			ZIndex:         cmd.ZIndex,
			Virtual:        cmd.Virtual,
			CursorMove:     cmd.CursorMove,
			AndPlace:       andPlace,
			WindowX:        windowX,
			WindowY:        windowY,
			ContentCols:    contentCols,
			ContentRows:    contentRows,
			ContentOffsetX: contentOffsetX,
			ContentOffsetY: contentOffsetY,
			CursorX:        cursorX,
			CursorY:        cursorY,
			ScrollbackLen:  scrollbackLen,
			IsAltScreen:    isAltScreen,
		}
		kp.pendingDirectData[windowID] = pending
	}

	// Abort a runaway transmission before it exhausts memory. A guest can
	// stream endless m=1 chunks without ever sending m=0; kitty's own limit
	// is on this order (tens of MB).
	if len(pending.Data)+len(cmd.Data) > maxPassthroughTransmitBytes {
		kittyPassthroughLog("forwardTransmit: aborting oversized transmission (%d + %d bytes)",
			len(pending.Data), len(cmd.Data))
		delete(kp.pendingDirectData, windowID)
		return nil
	}
	pending.Data = append(pending.Data, cmd.Data...)

	kittyPassthroughLog("forwardTransmit: accumulated %d bytes, total=%d, more=%v",
		len(cmd.Data), len(pending.Data), cmd.More)

	// If more chunks coming, wait for them
	if cmd.More {
		return nil
	}

	// Final chunk: process the complete image.
	defer delete(kp.pendingDirectData, windowID)

	if len(pending.Data) == 0 {
		kittyPassthroughLog("forwardTransmit: no data accumulated, skipping")
		return nil
	}

	// Get/allocate host ID.
	// - Guest image ID == 0 is kitty's "auto-assign" sentinel; each transmit
	//   with ID 0 is a DISTINCT image (chafa uses 0 for every invocation).
	//   Always allocate a fresh host ID so multiple chafa images coexist in
	//   scrollback without overwriting each other.
	// - For non-zero guest IDs, reuse the same host ID on re-transmit so the
	//   image data is replaced in place.
	if kp.imageIDMap[windowID] == nil {
		kp.imageIDMap[windowID] = make(map[uint32]uint32)
	}
	var hostID uint32
	if pending.ImageID == 0 {
		hostID = kp.allocateHostID()
	} else {
		var reusingID bool
		hostID, reusingID = kp.imageIDMap[windowID][pending.ImageID]
		if !reusingID {
			hostID = kp.allocateHostID()
			kp.imageIDMap[windowID][pending.ImageID] = hostID
		}
	}

	hostX := pending.WindowX + pending.ContentOffsetX + pending.CursorX
	hostY := pending.WindowY + pending.ContentOffsetY + pending.CursorY

	contentWidth, contentHeight := pending.ContentCols, pending.ContentRows

	// A PNG usually comes without s= and v=, as its size is in its own
	// header. Without it the placement below had no cells, and the refresh
	// pass never put an a=T PNG on the host.
	if (pending.Width <= 0 || pending.Height <= 0) && pending.Format == vt.KittyFormatPNG {
		if w, h, ok := pngSize(pending.Data, pending.Compression == vt.KittyCompressionZlib); ok {
			pending.Width, pending.Height = w, h
		}
	}

	// pending carries what the first chunk said about the box and the pixel size;
	// a continuation chunk has only data.
	box := vt.KittyCommand{
		Columns:      pending.Columns,
		Rows:         pending.Rows,
		Width:        pending.Width,
		Height:       pending.Height,
		SourceX:      pending.SourceX,
		SourceY:      pending.SourceY,
		SourceWidth:  pending.SourceWidth,
		SourceHeight: pending.SourceHeight,
		XOffset:      pending.XOffset,
		YOffset:      pending.YOffset,
		ZIndex:       pending.ZIndex,
	}
	imgRows, imgCols := kp.calculateImageCells(&box)
	native := kp.nativeScale(&box)

	displayCols := imgCols
	displayRows := imgRows
	if displayCols > contentWidth && contentWidth > 0 {
		displayCols = contentWidth
	}
	if displayRows > contentHeight && contentHeight > 0 {
		displayRows = contentHeight
	}

	// Send the difference from the frame the host already holds when that is
	// possible; the whole bitmap only when it is not. A repainting guest sends
	// the same image over and over, and the whole bitmap is the expensive way
	// to say a corner of it moved.
	//
	// Only an image the guest named can be patched. Under i=0 the host id is
	// fresh every transmit, so there is never a previous frame under it to
	// compare against; see emitBitmap.
	update := kp.emitBitmap(windowID, hostID, pending.Format, pending.Compression,
		pending.Width, pending.Height, pending.Data, pending.ImageID != 0)
	kp.keepImage(windowID, hostID, &keptImage{
		guestID: pending.ImageID, format: pending.Format, compression: pending.Compression,
		width: pending.Width, height: pending.Height, data: pending.Data,
	})
	if update == bitmapFull {
		if kp.pendingGraphicsFull() {
			// Drop the bitmap rather than queue it behind a host that is
			// already this far behind. The render loop drains pendingOutput,
			// and a guest animating faster than that loop runs hands over a
			// whole new bitmap every frame: chafa on a gif queued 7GB of them.
			//
			// The bookkeeping below still runs, so the cursor advances by the
			// rows and columns the image would have taken and the pane's
			// layout is undisturbed. What the user sees is the frame before
			// this one, held a moment longer, which is what dropping a frame
			// means everywhere else in this file.
			//
			// emitBitmap kept this frame as the one the host holds. It is not,
			// so it is forgotten: the next frame goes whole, rather than as
			// nothing (an equal frame) or a patch of a frame the host never had.
			kp.forgetBitmaps(windowID, hostID)
			kittyPassthroughLog("forwardTransmit: dropping a %d byte bitmap, %d bytes already queued",
				len(pending.Data), len(kp.pendingOutput))
		} else {
			kp.pendingOutput = append(kp.pendingOutput, kp.buildInlineChunks(
				hostID, pending.Format, pending.Compression,
				pending.Width, pending.Height, pending.Data)...)
		}
	}

	kittyPassthroughLog("forwardTransmit: %d bitmap bytes, update=%d, hostID=%d, imgSize=(%d,%d) srcXYWH=(%d,%d,%d,%d) imgPixels=(%d,%d)",
		len(pending.Data), update, hostID, imgCols, imgRows,
		pending.SourceX, pending.SourceY, pending.SourceWidth, pending.SourceHeight,
		pending.Width, pending.Height)

	// a=T with U=1: the image goes where the guest's placeholder cells are,
	// so there is nothing for tuios to position.
	if pending.AndPlace && pending.Virtual {
		kp.declareVirtualPlacement(windowID, hostID, pending.PlacementID, pending.Columns, pending.Rows, pending.ZIndex)
		return nil
	}

	// Track placement for RefreshAllPlacements
	if kp.placements[windowID] == nil {
		kp.placements[windowID] = make(map[placementKey]*PassthroughPlacement)
	}
	if existing := kp.placements[windowID][imageKey(hostID)]; existing != nil && update != bitmapFull {
		// The bitmap was patched in place or not sent at all, so the image on
		// the host is already the right one and does not have to be re-sent.
		// The record of where it goes is a different question and is rewritten
		// in full, the way the file and shared-memory path rewrites it.
		//
		// Refreshing only the position would freeze a pane's width. The cell
		// box an image is drawn into is the pane's, not the bitmap's, and the
		// pane changes size under a bitmap that does not: a guest still
		// painting the frame it has while its pane grows sends frame after
		// frame that patches cleanly, and each one would leave the cell count
		// from the pane the image was first transmitted for. The refresh pass
		// cannot recover it (it clamps what the record holds and never widens
		// it), so the image would stay cropped to the old pane, with the new
		// columns blank, until something forced a whole bitmap through. Rows
		// are not affected, because the refresh recomputes those from the
		// image's own row count.
		existing.DataDirty = existing.DataDirty || existing.drawnDifferently(pending.XOffset, pending.YOffset, pending.ZIndex, native) ||
			existing.HostX != hostX || existing.HostY != hostY
		existing.XOffset, existing.YOffset, existing.ZIndex, existing.Native = pending.XOffset, pending.YOffset, pending.ZIndex, native
		existing.HostX, existing.HostY = hostX, hostY
		existing.AbsoluteLine = pending.ScrollbackLen + pending.CursorY
		existing.GuestX = pending.CursorX
		existing.Cols = displayCols
		existing.ImageCols = imgCols
		existing.Rows = imgRows
		existing.DisplayRows = displayRows
		existing.SourceX = pending.SourceX
		existing.SourceY = pending.SourceY
		existing.SourceWidth = pending.SourceWidth
		existing.SourceHeight = pending.SourceHeight
		existing.ImagePixelWidth = pending.Width
		existing.ImagePixelHeight = pending.Height
		existing.PlacedOnAltScreen = pending.IsAltScreen
		if pending.AndPlace {
			return &PlacementResult{
				Rows:       imgRows,
				Cols:       imgCols,
				CursorMove: pending.CursorMove,
			}
		}
		return nil
	}
	kp.putPlacement(windowID, imageKey(hostID), &PassthroughPlacement{
		GuestImageID:      pending.ImageID,
		GuestPlacementID:  pending.PlacementID,
		HostImageID:       hostID,
		WindowID:          windowID,
		GuestX:            pending.CursorX,
		AbsoluteLine:      pending.ScrollbackLen + pending.CursorY,
		HostX:             hostX,
		HostY:             hostY,
		Cols:              displayCols,
		ImageCols:         imgCols,
		Rows:              imgRows,
		DisplayRows:       displayRows,
		SourceX:           pending.SourceX,
		SourceY:           pending.SourceY,
		SourceWidth:       pending.SourceWidth,
		SourceHeight:      pending.SourceHeight,
		XOffset:           pending.XOffset,
		YOffset:           pending.YOffset,
		ZIndex:            pending.ZIndex,
		Virtual:           pending.Virtual,
		Native:            native,
		Hidden:            true, // RefreshAllPlacements places it
		PlacedOnAltScreen: pending.IsAltScreen,
		// The image's native pixel dimensions from the s/v params. These are
		// what the image ACTUALLY has on disk/in kitty, independent of the
		// client's notion of cell size. placeOne uses these to derive accurate
		// pixels-per-row for source-region cropping, which is critical in
		// web/daemon mode where the client and daemon may have different
		// terminal cell sizes.
		ImagePixelWidth:  pending.Width,
		ImagePixelHeight: pending.Height,
	})

	// Return PlacementResult if the original transmission was a TransmitPlace.
	// This triggers whitespace reservation in the guest terminal so the cursor
	// advances past where the image will be placed.
	if pending.AndPlace {
		return &PlacementResult{
			Rows:       imgRows,
			Cols:       imgCols,
			CursorMove: pending.CursorMove,
		}
	}
	return nil
}

func (kp *KittyPassthrough) forwardFileTransmit(cmd *vt.KittyCommand, windowID string, andPlace bool, windowX, windowY, contentCols, contentRows, contentOffsetX, contentOffsetY, cursorX, cursorY, scrollbackLen int, isAltScreen bool) {
	if cmd.FilePath == "" {
		return
	}

	// The path is whatever the pane printed. It is checked before anything
	// opens, stats or forwards it. See kitty_file_medium.go.
	filePath, ok := kp.kittyMediumPath(cmd)
	if !ok {
		kittyPassthroughLog("forwardFileTransmit: refusing medium=%c path=%q", cmd.Medium, cmd.FilePath)
		return
	}

	kittyPassthroughLog("forwardFileTransmit: file=%s, andPlace=%v, medium=%c", filePath, andPlace, cmd.Medium)

	// When the host terminal cannot read files on this machine, read the file
	// ourselves and divert into the direct-transmission path so the bytes
	// reach it inline. That is always the case for a browser target: the
	// tuios-web build (inlineGraphics), and equally a native tuios whose own
	// host happens to be a browser client such as sip's, which the capability
	// probe reports through KittyFileTransfer. Critical for apps like youterm
	// / mpv that use shared-memory frames (t=s, /dev/shm/...) and for any t=f
	// / t=t transmission. Guests that honour our a=q answer stream directly
	// and never reach this path; this covers the ones that do not ask.
	if !kp.hostReadsFiles() {
		kp.forwardFileTransmitInline(cmd, filePath, windowID, andPlace,
			windowX, windowY, contentCols, contentRows,
			contentOffsetX, contentOffsetY,
			cursorX, cursorY, scrollbackLen, isAltScreen)
		return
	}

	// Every size below is measured in the image's own pixels. A PNG sent by
	// name usually states none, and the bytes that hold it are in the file.
	sized := *cmd
	sized.Width, sized.Height = kp.mediumPixels(cmd, windowID, filePath)

	// Reuse existing host ID if this window already has a placement for this
	// guest image ID. This eliminates delete+re-place flicker for video playback:
	// transmitting with the same ID replaces the image data in-place, and the
	// existing placement automatically shows the new frame.
	//
	// Guest image ID == 0 is kitty's "auto-assign" sentinel; each transmit with
	// ID 0 is a DISTINCT image (youterm's thumbnails, chafa, etc. all use 0).
	// Always allocate a fresh host ID so they coexist instead of overwriting.
	if kp.imageIDMap[windowID] == nil {
		kp.imageIDMap[windowID] = make(map[uint32]uint32)
	}

	hostID, reusingID := kp.imageIDMap[windowID][cmd.ImageID]
	if !reusingID || cmd.ImageID == 0 {
		hostID = kp.allocateHostID()
		if cmd.ImageID != 0 {
			kp.imageIDMap[windowID][cmd.ImageID] = hostID
		}
	} else if andPlace {
		// Reusing ID: check if dimensions changed (e.g., window resize).
		// If so, delete old placement so it gets recreated at the new size.
		// An image at its own pixels takes one more cell when its offset grows,
		// and the placement it replaces goes with it: there is no box to redo.
		if p := kp.placements[windowID][imageKey(hostID)]; p != nil {
			imgRows, imgCols := kp.calculateImageCells(&sized)
			if (p.Rows != imgRows || p.Cols != imgCols) && !p.Native {
				kp.deleteOnePlacement(p)
				kp.dropPlacement(windowID, imageKey(hostID))
			}
		}
	}
	kittyPassthroughLog("forwardFileTransmit: mapped guestID=%d -> hostID=%d for window=%s", cmd.ImageID, hostID, windowID[:min(8, len(windowID))])

	// A frame the host is already showing is not sent again.
	//
	// A guest streaming through a file re-sends whether or not anything moved:
	// a page with a caret on it hands over a whole new bitmap several times a
	// second, every one of them the picture already on screen. Forwarding those
	// costs the host a re-read of the file and, because a re-transmitted image
	// does not repaint the placement drawn from the old one, a delete and a
	// redraw of the whole image to go with it. That is the flicker: a still
	// page redrawn a few times a second forever.
	//
	// The other two transmission paths drop an unchanged frame: the direct one
	// by diffing the bitmap, the inline one by hashing it. This path is harder,
	// because its whole point is to hand the host a path instead of reading the
	// bytes. Reading them only to hash them is a great deal
	// cheaper than what it saves, and nothing is kept: four bytes per image.
	native := kp.nativeScale(&sized)
	if !kp.forwardFileFrameIsNew(filePath, windowID, hostID, cmd) {
		// The pixels are the ones on screen, but where they go may not be: a
		// guest is free to move the cursor and hand over the same picture
		// again, and that is a request to draw it somewhere else. So the
		// position is taken from this frame even though the frame itself is
		// not sent, and the refresh pass re-places only if it actually moved.
		// Marking the data dirty is what is skipped, because the data is not.
		// A transmit that does not place (a=t) moves nothing, wherever the
		// cursor is, as it changes no geometry when its frame is new.
		if existing := kp.placements[windowID][imageKey(hostID)]; existing != nil && andPlace {
			// The refresh pass compares against what it placed, so the frame
			// that moved or restacked the picture says so.
			existing.DataDirty = existing.DataDirty || existing.drawnDifferently(cmd.XOffset, cmd.YOffset, cmd.ZIndex, native) ||
				existing.HostX != windowX+contentOffsetX+cursorX || existing.HostY != windowY+contentOffsetY+cursorY
			existing.XOffset, existing.YOffset, existing.ZIndex, existing.Native = cmd.XOffset, cmd.YOffset, cmd.ZIndex, native
			if native {
				existing.Rows, existing.ImageCols = kp.calculateImageCells(&sized)
				existing.Cols = min(existing.ImageCols, max(contentCols, 1))
				existing.DisplayRows = min(existing.Rows, max(contentRows, 1))
			}
			existing.GuestX = cursorX
			existing.AbsoluteLine = scrollbackLen + cursorY
			existing.HostX = windowX + contentOffsetX + cursorX
			existing.HostY = windowY + contentOffsetY + cursorY
			existing.PlacedOnAltScreen = isAltScreen
		}
		kittyPassthroughLog("forwardFileTransmit: identical frame for hostID=%d, sending nothing", hostID)
		// The host is not sent this name, so it will not delete the object.
		releaseKittyMedium(cmd, filePath)
		return
	}

	// Kept for a screenshot before the host is sent the name: for t=t and
	// t=s the host deletes the object once it has read it.
	//
	// Not for an a=t under i=0: it has no id a later a=p could name, so
	// nothing ever shows it, and a path entry counts no bytes against the
	// bound, so one kept for it would never be evicted. The direct path keeps
	// nothing for it either.
	if andPlace || cmd.ImageID != 0 {
		kp.keepFileMedium(cmd, windowID, hostID, filePath, !reusingID || cmd.ImageID == 0)
	}

	// PERFORMANCE: Forward the file path directly to the host terminal.
	// The host (Ghostty/Kitty) reads the file itself, so there is no need to
	// read the entire file into memory, base64 encode it, and chunk it.
	// For t=s (shm), send the original shm name (NOT /dev/shm/ prefixed path).
	// The host terminal prepends /dev/shm/ itself.
	// For t=f/t=t, send the full file path.
	encodePath := cmd.FilePath // Original name from the guest
	if cmd.Medium != vt.KittyMediumSharedMemory {
		encodePath = filePath // Use potentially modified path for non-shm
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(encodePath))

	hostX := windowX + contentOffsetX + cursorX
	hostY := windowY + contentOffsetY + cursorY

	contentWidth, contentHeight := contentCols, contentRows

	// Calculate image dimensions in cells
	// Note: calculateImageCells returns (rows, cols) in that order
	imgRows, imgCols := kp.calculateImageCells(&sized)

	// Cap to the content area (not the cursor position) to allow full-height
	// images. The image will be repositioned by RefreshAllPlacements after
	// scrolling.
	displayCols := imgCols
	displayRows := imgRows
	if displayCols > contentWidth && contentWidth > 0 {
		displayCols = contentWidth
	}
	if displayRows > contentHeight && contentHeight > 0 {
		displayRows = contentHeight
	}

	kittyPassthroughLog("forwardFileTransmit: hostID=%d, hostPos=(%d,%d), imgSize=(%d,%d), displaySize=(%d,%d), contentArea=(%d,%d)",
		hostID, hostX, hostY, imgCols, imgRows, displayCols, displayRows, contentWidth, contentHeight)

	// Build a single transmit command with the correct medium type.
	// The host terminal reads the file/shm directly, so no chunking is needed.
	//
	// For video playback (reusing ID + andPlace), use a=T (transmit+place)
	// to avoid race conditions where RefreshAllPlacements runs before the
	// new transmit arrives. For first frames (new ID), use a=t and let
	// RefreshAllPlacements handle placement.
	var buf bytes.Buffer
	buf.WriteString("\x1b_G")

	// Use the original medium type: f=file, s=shared memory, t=temp file
	medium := "f"
	switch cmd.Medium {
	case vt.KittyMediumSharedMemory:
		medium = "s"
	case vt.KittyMediumTempFile:
		medium = "t"
	}

	// Always transmit-only here. Placement is handled either by:
	// - Video immediate path (isVideoFrame) which uses a=T with positioning
	// - RefreshAllPlacements which sends a=p for non-video images
	action := "t"

	fmt.Fprintf(&buf, "a=%s,t=%s,i=%d,f=%d,s=%d,v=%d,q=2",
		action, medium, hostID, cmd.Format, cmd.Width, cmd.Height)
	if cmd.Compression == vt.KittyCompressionZlib {
		buf.WriteString(",o=z")
	}
	if displayCols > 0 && !native {
		fmt.Fprintf(&buf, ",c=%d", displayCols)
	}
	if displayRows > 0 && !native {
		fmt.Fprintf(&buf, ",r=%d", displayRows)
	}
	if cmd.SourceX > 0 {
		fmt.Fprintf(&buf, ",x=%d", cmd.SourceX)
	}
	if cmd.SourceY > 0 {
		fmt.Fprintf(&buf, ",y=%d", cmd.SourceY)
	}
	// An image bigger than the pane is capped to it above, and kitty maps
	// whatever source rectangle it is given onto that cell area. So a cap
	// without a matching source rectangle is not a crop, it is a scale: the
	// whole bitmap squeezed into fewer cells. Capping height alone, which is
	// what this did, squeezes one axis and not the other, and a bitmap squeezed
	// on one axis is a stretched picture. Both axes get a source rectangle, or
	// neither does.
	//
	// The pixels per cell come from the image's own dimensions divided by its
	// own cell footprint, not from the host's cell size. Those agree only while
	// the guest is drawing at the size it was last given, and the interesting
	// case here is precisely the one where it is not: a browser keeps painting
	// at the old size for as long as its relayout takes.
	sourceWidth, sourceHeight := cmd.SourceWidth, cmd.SourceHeight
	if sourceWidth == 0 && displayCols < imgCols && imgCols > 0 && sized.Width > 0 {
		sourceWidth = displayCols * (sized.Width / imgCols)
	}
	if sourceHeight == 0 && displayRows < imgRows && imgRows > 0 && sized.Height > 0 {
		sourceHeight = displayRows * (sized.Height / imgRows)
	}
	if sourceWidth > 0 {
		fmt.Fprintf(&buf, ",w=%d", sourceWidth)
	}
	if sourceHeight > 0 {
		fmt.Fprintf(&buf, ",h=%d", sourceHeight)
	}
	if cmd.XOffset > 0 {
		fmt.Fprintf(&buf, ",X=%d", cmd.XOffset)
	}
	if cmd.YOffset > 0 {
		fmt.Fprintf(&buf, ",Y=%d", cmd.YOffset)
	}
	if cmd.ZIndex != 0 {
		fmt.Fprintf(&buf, ",z=%d", cmd.ZIndex)
	}
	buf.WriteByte(';')
	buf.WriteString(encoded)
	buf.WriteString("\x1b\\")

	// For video (reusing ID + shm), write IMMEDIATELY to host terminal.
	// File/shm-based video is time-critical: mpv overwrites the shm/file
	// with the next frame almost instantly.
	// For non-video (first image, icat), always transmit via pendingOutput
	// and let RefreshAllPlacements handle placement with proper clipping.
	// Video: reusing ID + chunked (more=true on first chunk).
	// icat/youterm: may reuse ID but sends single unchunked command (more=false).
	isVideoFrame := reusingID && andPlace && cmd.More

	// a=T with U=1: the image goes where the guest's placeholder cells are,
	// so nothing is recorded for the refresh pass to position.
	if andPlace && cmd.Virtual {
		kp.pendingOutput = append(kp.pendingOutput, buf.Bytes()...)
		kp.declareVirtualPlacement(windowID, hostID, cmd.PlacementID, cmd.Columns, cmd.Rows, cmd.ZIndex)
		return
	}

	// A frame named by a file is one command, never chunked, so the test above
	// never sees one. A guest that sends a=T again under an id it already used
	// is streaming frames (a compositor in a pane, mpv with shared memory, a
	// browser, a remote desktop viewer through a ring of t=f files), and each
	// frame used to wait in the queue for the render loop to place it again: an
	// a=t now and an a=p on the next pass. Two frames that came between passes
	// were both read by the host, and only the second was drawn.
	//
	// That holds for t=f as for t=s and t=t. A t=f file is the guest's to keep
	// and may be written again at any time, but a frame that waits for the
	// render loop waits longer than one sent now, so the queue never kept the
	// file's bytes safe.
	// When the last pass placed the whole image exactly where this frame goes,
	// the frame is that placement's new picture, so it travels as one a=T under
	// the placement's own id. Anything else (a moved pane, a crop, a window over
	// it) still goes through the refresh pass, which is what knows about those.
	//
	// A frame outside a synchronized update is written now. A frame inside one
	// is held like everything else in that update (see kitty_sync_hold.go), and
	// it needs no placement after it. When it is the whole update and the next
	// frame comes before the render loop sends it, the host would read a whole
	// frame it never draws, so the next frame replaces it.
	placedNow := false
	if !isVideoFrame && reusingID && andPlace &&
		kp.hostOut != nil && kp.streamFrameFitsPlacement(windowID, hostID, hostX, hostY,
		displayCols, displayRows, imgCols, imgRows, isAltScreen) {
		guestOpen, guestSerial := false, uint64(0)
		if probe := kp.syncProbes[windowID]; probe != nil {
			guestOpen, guestSerial = probe()
		}
		h := kp.held[windowID]
		firstInUpdate := guestOpen && (h == nil || h.serial != guestSerial || (len(h.buf) == 0 && !h.bypass))
		if guestOpen || h == nil {
			p := kp.placements[windowID][imageKey(hostID)]
			frame := bytes.Replace(buf.Bytes(), []byte("a=t,"),
				fmt.Appendf(nil, "a=T,p=%d,C=1,", p.PlacementID), 1)
			start := len(kp.pendingOutput)
			kp.pendingOutput = append(kp.pendingOutput, "\x1b7"...)
			kp.pendingOutput = fmt.Appendf(kp.pendingOutput, "\x1b[%d;%dH", p.HostY+1, p.HostX+1)
			kp.pendingOutput = append(kp.pendingOutput, frame...)
			kp.pendingOutput = append(kp.pendingOutput, "\x1b8"...)
			switch {
			case firstInUpdate:
				kp.replaceHeldStreamFrame(windowID, hostID, cmd)
				kp.noteHeldStreamFrame(windowID, hostID, guestSerial, len(kp.pendingOutput)-start, cmd, filePath)
			case guestOpen:
				// It joins the update it is part of, in order.
			default:
				// Everything queued before it goes first, in the same write, so
				// the host never takes an older frame after this one.
				kp.flushToHost()
			}
			placedNow = true
		}
	} else if isVideoFrame && kp.hostOut != nil {
		// Override to a=T for video immediate flush (buf was built with a=t)
		bufBytes := bytes.Replace(buf.Bytes(), []byte("a=t,"), []byte("a=T,"), 1)

		// Bounds check for video
		visible := windowX >= 0 && windowY >= 0 && hostX >= 0 && hostY >= 0
		if visible && displayCols > 0 {
			visible = hostX+displayCols <= windowX+contentOffsetX+contentWidth
		}
		if visible && displayRows > 0 {
			visible = hostY+displayRows <= windowY+contentOffsetY+contentHeight
		}
		if visible && kp.screenWidth > 0 && kp.screenHeight > 0 {
			// The last row stays free, as the refresh pass keeps it: an image
			// that reaches it makes the host scroll. An image that ends on
			// the row above it fits.
			if hostX+displayCols > kp.screenWidth || hostY+displayRows > kp.screenHeight-1 {
				visible = false
			}
		}

		// This runs on the VT-callback goroutine with kp.mu held (ForwardCommand
		// takes it at entry). Route the write through writeHostSequence so it
		// serializes against WriteToHost/asyncFrameWriter/flushToHost via hostMu
		// (kp.mu outer, hostMu inner) and cannot tear their sync triples.
		// This write skips the queue, so what the window holds goes first.
		kp.unholdWindow(windowID)
		if visible {
			var posCmd []byte
			posCmd = append(posCmd, syncBegin...)
			posCmd = append(posCmd, fmt.Sprintf("\x1b[%d;%dH", hostY+1, hostX+1)...)
			posCmd = append(posCmd, bufBytes...)
			posCmd = append(posCmd, syncEnd...)
			kp.writeHostSequence(posCmd)
		} else {
			// The frame is not sent, so the host will not delete its object.
			releaseKittyMedium(cmd, filePath)
			if hostID > 0 {
				var del []byte
				del = append(del, syncBegin...)
				del = append(del, fmt.Sprintf("\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", hostID)...)
				del = append(del, syncEnd...)
				kp.writeHostSequence(del)
			}
		}
	} else {
		kp.pendingOutput = append(kp.pendingOutput, buf.Bytes()...)
	}

	// A name that went to the host is the host's to delete (t=s and t=t)
	// once it has read it. One that did not is deleted above. See
	// kitty_medium_release.go.

	// Store placement using hostID as key (cmd.ImageID is often 0 for new images)
	if kp.placements[windowID] == nil {
		kp.placements[windowID] = make(map[placementKey]*PassthroughPlacement)
	}
	if existing := kp.placements[windowID][imageKey(hostID)]; existing != nil {
		// A stream re-transmitting the same image id has its placement
		// already on the host, at a size this path has checked, so the entry is
		// refreshed in place rather than rebuilt for every guest frame.
		//
		// The placement still has to be re-sent. Transmitting an image id the
		// host already holds replaces the stored image, and the placement drawn
		// from the old data does not follow: without a fresh a=p the pane holds
		// the first frame and every frame after it is stored and never shown,
		// which is a whole compositor-in-a-pane frozen on its first paint. So
		// the data is marked dirty and the render pass re-places it, without the
		// delete that rebuilding the entry used to imply.
		// A frame written at once above is already placed.
		existing.DataDirty = !placedNow
		// A size this frame does not state, and whose header did not read,
		// is unknown rather than zero. The size the placement already has is
		// the better guess: zero measures the crop in the host's cell. This
		// holds for an a=T too, on purpose: one with a new c= or r= and no
		// size it can read keeps the old picture's size, which is still
		// nearer than the host's cell.
		if sized.Width > 0 && sized.Height > 0 {
			existing.ImagePixelWidth = sized.Width
			existing.ImagePixelHeight = sized.Height
		}
		// A transmit that does not place (a=t) replaces the image and nothing
		// else. The placement keeps the cell box and crop its own command gave
		// it. Taken from the a=t they would be the picture's own size, and a
		// cropped placement would come back uncropped over the panes beside it.
		if !andPlace {
			kittyPassthroughLog("forwardFileTransmit: replaced the data of hostID=%d, placement kept", hostID)
			return
		}
		existing.XOffset, existing.YOffset, existing.ZIndex, existing.Native = cmd.XOffset, cmd.YOffset, cmd.ZIndex, native
		existing.GuestX = cursorX
		existing.AbsoluteLine = scrollbackLen + cursorY
		existing.HostX = hostX
		existing.HostY = hostY
		existing.Cols = displayCols
		existing.ImageCols = imgCols
		existing.Rows = imgRows
		existing.DisplayRows = displayRows
		existing.SourceX = cmd.SourceX
		existing.SourceY = cmd.SourceY
		existing.SourceWidth = cmd.SourceWidth
		existing.SourceHeight = cmd.SourceHeight
		existing.PlacedOnAltScreen = isAltScreen
		kittyPassthroughLog("forwardFileTransmit: refreshed placement hostID=%d in place", hostID)
		return
	}
	// A transmit that does not place (a=t) stores the image and shows nothing,
	// which is how the direct path passes it through. The a=p that follows
	// makes its own placement, at the size it asks for. One made here as well
	// is drawn by the refresh passes at the image's own size: a second copy.
	if !andPlace {
		return
	}
	kp.putPlacement(windowID, imageKey(hostID), &PassthroughPlacement{
		GuestImageID:      cmd.ImageID,
		GuestPlacementID:  cmd.PlacementID,
		HostImageID:       hostID,
		WindowID:          windowID,
		GuestX:            cursorX,
		AbsoluteLine:      scrollbackLen + cursorY,
		HostX:             hostX,
		HostY:             hostY,
		Cols:              displayCols,
		ImageCols:         imgCols,     // Uncapped, so a crop can be measured against it
		Rows:              imgRows,     // Original image rows (for scroll clipping)
		DisplayRows:       displayRows, // Capped rows for initial display
		SourceX:           cmd.SourceX,
		SourceY:           cmd.SourceY,
		SourceWidth:       cmd.SourceWidth,
		SourceHeight:      cmd.SourceHeight,
		XOffset:           cmd.XOffset,
		YOffset:           cmd.YOffset,
		ZIndex:            cmd.ZIndex,
		Virtual:           cmd.Virtual,
		Native:            native,
		Hidden:            true, // Start hidden, RefreshAllPlacements will place it
		PlacedOnAltScreen: isAltScreen,
		// The image's own pixel dimensions (see mediumPixels). Without them
		// every source rectangle is derived from a guess at the host's cell
		// size instead of from the image, and a guess that is wrong by any
		// amount scales the bitmap by exactly that ratio.
		ImagePixelWidth:  sized.Width,
		ImagePixelHeight: sized.Height,
	})
	kittyPassthroughLog("forwardFileTransmit: stored placement hostID=%d (hidden, waiting for refresh)", hostID)
}

// drawnDifferently reports whether a frame asks for what the host's placement
// does not show: another offset or layer, or a change between a box and the
// image's own pixels. A guest that draws from patches reuses an id at a new place
// and layer, with the same pixels as often as not.
func (p *PassthroughPlacement) drawnDifferently(xOffset, yOffset int, z int32, native bool) bool {
	return p.XOffset != xOffset || p.YOffset != yOffset || p.ZIndex != z || p.Native != native
}

// streamFrameFitsPlacement reports whether a streamed frame lands exactly on
// the placement the last refresh pass made for its image: the whole image, at
// the same cells, uncropped and unoccluded, on the same screen. Only then can
// the frame go out without the refresh pass. Callers hold kp.mu.
func (kp *KittyPassthrough) streamFrameFitsPlacement(
	windowID string, hostID uint32,
	hostX, hostY, displayCols, displayRows, imgCols, imgRows int,
	isAltScreen bool,
) bool {
	p := kp.placements[windowID][imageKey(hostID)]
	if p == nil || p.Hidden || p.DataDirty || p.PlacementID == 0 {
		return false
	}
	if p.PlacedOnAltScreen != isAltScreen {
		return false
	}
	if len(p.Slices) > 1 || p.placedSlices > 1 || p.ClipTop != 0 || p.ClipBottom != 0 || p.ClipLeft != 0 {
		return false
	}
	if displayCols != imgCols || displayRows != imgRows {
		return false
	}
	return p.HostX == hostX && p.HostY == hostY &&
		p.Cols == displayCols && p.Rows == imgRows &&
		p.MaxShowableCols == displayCols && p.MaxShowable == displayRows
}

// forwardFileTransmitInline handles file / shm / temp-file kitty transmits
// when the host terminal cannot read server-local files (tuios-web's browser
// target). We read the file ourselves, base64 encode it, and emit a normal
// direct (t=d) transmission so the bytes reach the browser through the sip
// PTY. A placement entry is created in the standard hidden-until-refresh
// state so RefreshAllPlacements will emit the matching a=p on the next
// render cycle, identical to the native-mode flow.
func (kp *KittyPassthrough) forwardFileTransmitInline(
	cmd *vt.KittyCommand,
	filePath string,
	windowID string,
	andPlace bool,
	windowX, windowY, contentCols, contentRows int,
	contentOffsetX, contentOffsetY int,
	cursorX, cursorY int,
	scrollbackLen int,
	isAltScreen bool,
) {
	// tuios reads this object itself, or drops it unread, so it is the last
	// reader on every path out of here. See kitty_medium_release.go.
	defer releaseKittyMedium(cmd, filePath)

	// While a full-screen overlay is up, drop remote video frames so a new frame
	// cannot redraw over it. SetOverlayActive already deleted the on-screen image
	// and cleared the frame hashes, so the stream re-places once the overlay
	// closes. The overlay path is only for a real remote terminal; the inline
	// overlay (tuios-web) manages its own visibility.
	if kp.overlayActive && kp.remoteClient {
		return
	}

	// Cheap early drop: a reused frame that cannot ship yet would be dropped
	// after we spent a file read, a zlib pass and a base64 encode on it. Skip
	// all of that here. This is the main lever against the input lag under a
	// video flood: the VT callback returns immediately instead of burning CPU
	// on a frame that never ships.
	//
	// Two things say it cannot ship: the async writer still holds the last
	// one, and the host still writing the last one (hostBacklogged). The
	// second matters even where the first never triggers, because a guest
	// rendering faster than the terminal paints will otherwise keep handing us
	// frames to queue in front of the render loop, and the render loop is what
	// carries the user's keystrokes.
	//
	// Only a reused stream is dropped. A first frame has nothing on screen
	// behind it, so dropping it shows the user nothing at all.
	if cmd.ImageID != 0 {
		if id, reusing := kp.imageIDMap[windowID][cmd.ImageID]; reusing && kp.hasLiveFrame(windowID, id) {
			if kp.hostBacklogged() {
				kittyPassthroughLog("forwardFileTransmitInline: early-drop reused frame (host still writing)")
				return
			}
			if len(kp.asyncFrameCh) > 0 {
				kittyPassthroughLog("forwardFileTransmitInline: early-drop reused frame (async busy)")
				return
			}
		}
	}

	// filePath is guest-controlled (kitty APC t=f/t=t base64 path, or t=s
	// /dev/shm name). Stat first and reject anything that is not a regular
	// file: /dev/zero would read unboundedly and OOM the server, a FIFO would
	// hang this goroutine, and a device or directory has no image bytes. Only
	// Everything from here to the enqueue is the cost of preparing one frame,
	// paid inside the lock the render loop needs. It is charged against the
	// stream so the next frame waits for it, the same way a slow write is.
	prepStarted := time.Now()
	defer func() { kp.chargePacing(time.Since(prepStarted)) }()

	// plain files are safe to slurp, and only up to the transmit cap.
	var info os.FileInfo
	var err error
	if name, isObject := kittyShmObject(filePath); isObject {
		info, err = kittyshm.Stat(name)
	} else {
		info, err = os.Stat(filePath)
	}
	if err != nil {
		kittyPassthroughLog("forwardFileTransmitInline: stat %s failed: %v", filePath, err)
		return
	}
	if !info.Mode().IsRegular() {
		kittyPassthroughLog("forwardFileTransmitInline: refusing non-regular file %s (mode %v)", filePath, info.Mode())
		return
	}
	if info.Size() > maxPassthroughTransmitBytes {
		kittyPassthroughLog("forwardFileTransmitInline: refusing oversized file %s (%d bytes)", filePath, info.Size())
		return
	}

	f, err := openKittyObject(filePath, 0)
	if err != nil {
		kittyPassthroughLog("forwardFileTransmitInline: open %s failed: %v", filePath, err)
		return
	}
	// LimitReader is a hard ceiling in case the file grew past its stat size
	// (or is a special file that slipped past the regular-file check on some
	// platform); never read more than the cap.
	data, err := readFrameBytes(f, cmd)
	_ = f.Close()
	if err != nil {
		kittyPassthroughLog("forwardFileTransmitInline: read %s failed: %v", filePath, err)
		return
	}
	kittyPassthroughLog("forwardFileTransmitInline: read %d bytes from %s", len(data), filePath)

	// Skip an unchanged frame before any compress/encode/send. A browser
	// re-sends the same bitmap while idle (only a blinking cursor differs);
	// re-transmitting identical pixels is pure waste and adds to the lag. Only
	// for a reused stream on a remote terminal; the first frame of an id always
	// sends. Hash the raw bytes (before compression) so the comparison is stable.
	if kp.remoteClient && cmd.ImageID != 0 {
		if existingID, reusing := kp.imageIDMap[windowID][cmd.ImageID]; reusing {
			h := crc32.ChecksumIEEE(data)
			if kp.lastFrameHash[windowID][existingID] == h {
				kittyPassthroughLog("forwardFileTransmitInline: skip unchanged frame (hostID=%d)", existingID)
				return
			}
			if kp.lastFrameHash[windowID] == nil {
				kp.lastFrameHash[windowID] = make(map[uint32]uint32)
			}
			kp.lastFrameHash[windowID][existingID] = h
		}
	}

	// Compress the bitmap for a real remote terminal. Raw RGBA is width*height*4
	// bytes and dominates the ssh channel; kitty decompresses o=z itself, and UI
	// frames (large flat regions) shrink a lot. The overlay decodes bytes
	// directly and cannot decompress, so it is left uncompressed. Only compress
	// what the guest sent uncompressed.
	format := cmd.Format
	compression := cmd.Compression
	// Keep the pixels as the guest sent them. Compression below is for the
	// wire; the damage path compares what will actually be on screen, and two
	// frames that differ can compress to the same length.
	rawPixels := data
	if kp.remoteClient && compression == vt.KittyCompressionNone {
		if z := zlibCompress(data); z != nil && len(z) < len(data) {
			data = z
			compression = vt.KittyCompressionZlib
		}
	}

	// Get or allocate a host id. Video frames reuse the same guest id per
	// stream, so the second frame onward finds an existing placement and
	// just replaces the bitmap bytes (our overlay re-renders live
	// placements when their image id gets re-transmitted).
	if kp.imageIDMap[windowID] == nil {
		kp.imageIDMap[windowID] = make(map[uint32]uint32)
	}
	hostID, reusingID := kp.imageIDMap[windowID][cmd.ImageID]
	if !reusingID || cmd.ImageID == 0 {
		hostID = kp.allocateHostID()
		if cmd.ImageID != 0 {
			kp.imageIDMap[windowID][cmd.ImageID] = hostID
		}
	}
	// Kept for a screenshot. The bytes are read already, so this holds on to
	// them and copies nothing.
	kp.keepImage(windowID, hostID, keptFromCommand(cmd, rawPixels))

	// Cell dimensions. Match forwardFileTransmit semantics.
	imgRows, imgCols := kp.calculateImageCells(cmd)
	contentWidth, contentHeight := contentCols, contentRows
	displayCols := imgCols
	displayRows := imgRows
	if displayCols > contentWidth && contentWidth > 0 {
		displayCols = contentWidth
	}
	if displayRows > contentHeight && contentHeight > 0 {
		displayRows = contentHeight
	}

	hostX := windowX + contentOffsetX + cursorX
	hostY := windowY + contentOffsetY + cursorY

	// a=T with U=1: transmit, then declare the virtual placement. Both go
	// through the queue, not the async writer: retransmitting an id deletes
	// its placements on the host, so the declaration must follow the bytes.
	if andPlace && cmd.Virtual {
		if kp.emitBitmap(windowID, hostID, format, cmd.Compression, cmd.Width, cmd.Height, rawPixels, cmd.ImageID != 0) == bitmapFull {
			if kp.pendingGraphicsFull() {
				kittyPassthroughLog("forwardFileTransmitInline: dropping a %d byte virtual frame, %d bytes already queued",
					len(data), kp.pendingGraphicsBytes())
				return
			}
			kp.pendingOutput = append(kp.pendingOutput, kp.buildInlineChunks(
				hostID, format, compression, cmd.Width, cmd.Height, data)...)
		}
		kp.declareVirtualPlacement(windowID, hostID, cmd.PlacementID, cmd.Columns, cmd.Rows, cmd.ZIndex)
		return
	}

	// Real remote terminal (ssh) video: the host does not repaint an existing
	// placement when its bitmap is re-transmitted, and letting RefreshAllPlacements
	// place this image races the async re-transmit (its delete + re-place against
	// the new bitmap) and blanks the pane. Make each frame self-contained
	// (transmit AND place in one a=T at the tracked position), and keep the image
	// out of `placements` so the render loop never touches it. The overlay
	// (inlineGraphics) keeps its transmit-only path: it re-renders live placements
	// on re-transmit itself.
	if reusingID && kp.remoteClient {
		if kp.remoteVideo[windowID] == nil {
			kp.remoteVideo[windowID] = make(map[uint32]*remoteVideoState)
		}
		// First reused frame: hand the image off from RefreshAllPlacements to the
		// self-placing path, keeping the position it was first placed at.
		st := kp.remoteVideo[windowID][hostID]
		if st == nil {
			st = &remoteVideoState{hostX: hostX, hostY: hostY}
			if p := kp.placements[windowID][imageKey(hostID)]; p != nil && (p.HostX != 0 || p.HostY != 0) {
				st.hostX, st.hostY = p.HostX, p.HostY
			}
			kp.remoteVideo[windowID][hostID] = st
		}
		kp.dropPlacement(windowID, imageKey(hostID))
		// Record what the frame itself defines: content-relative position and
		// intrinsic size. The HOST geometry (st.hostX/hostY/showCols/showRows)
		// is owned by RefreshAllPlacements, which recomputes it from the live
		// window layout every render pass; overwriting it here with the (up to
		// a frame stale) snapshot geometry made the image trail and fight the
		// render loop during a drag.
		st.guestX, st.guestY = cursorX, cursorY
		st.cols, st.rows = displayCols, displayRows
		// The uncapped footprint too, so a frame bigger than its pane can be
		// cropped to what fits instead of squeezed into it.
		st.imgCols, st.imgRows = imgCols, imgRows
		st.altScreen = isAltScreen
		st.pxWidth, st.pxHeight = cmd.Width, cmd.Height

		// Enqueue the payload only; the writer resolves the placement geometry
		// under kp.mu when the frame is actually written.
		// The async writer skips the queue, so what the window holds goes
		// first.
		kp.unholdWindow(windowID)
		job := &remoteVideoJob{
			windowID:    windowID,
			hostID:      hostID,
			format:      format,
			compression: compression,
			width:       cmd.Width,
			height:      cmd.Height,
			encoded:     base64.StdEncoding.EncodeToString(data),
		}
		if !kp.queueAsyncFrame(asyncFrame{job: job}) {
			kittyPassthroughLog("forwardFileTransmitInline: dropped frame (async channel full)")
		}
		return
	}

	// A host that patches frames gets the difference instead of the bitmap.
	// That path is synchronous: a patch describes a change from one specific
	// frame, so unlike a whole bitmap it can never be dropped, and the async
	// queue below drops by design. It is affordable precisely because it is
	// small; the whole-bitmap writes that made async necessary are what it
	// replaces.
	if kp.canPatchBitmap(windowID, hostID) {
		switch kp.emitBitmap(windowID, hostID, format, cmd.Compression, cmd.Width, cmd.Height, rawPixels, true) {
		case bitmapUnchanged:
			kittyPassthroughLog("forwardFileTransmitInline: identical frame, sending nothing (hostID=%d)", hostID)
		case bitmapPatched:
			kittyPassthroughLog("forwardFileTransmitInline: patched hostID=%d instead of %d bytes", hostID, len(data))
		default:
			kp.pendingOutput = append(kp.pendingOutput, kp.buildInlineChunks(
				hostID, format, compression, cmd.Width, cmd.Height, data)...)
		}
		kp.trackInlinePlacement(cmd, windowID, hostID, hostX, hostY,
			displayCols, displayRows, imgCols, imgRows, cursorX, scrollbackLen, cursorY, isAltScreen)
		return
	}

	// Build the image as 4096-byte kitty chunks (t=d). Pass through
	// format / compression / size so the overlay knows how to decode.
	frameData := kp.buildInlineChunks(hostID, format, compression, cmd.Width, cmd.Height, data)

	kittyPassthroughLog("forwardFileTransmitInline: built %d bytes, hostID=%d, imgSize=(%d,%d), reusingID=%v",
		len(frameData), hostID, imgCols, imgRows, reusingID)

	if reusingID {
		// Video frame: send asynchronously so the VT callback and render
		// loop stay responsive. Drop frames if the writer is backed up
		// (channel full) to prevent unbounded lag. The writer skips the
		// queue, so what the window holds goes first.
		kp.unholdWindow(windowID)
		if !kp.queueAsyncFrame(asyncFrame{data: frameData}) {
			// Previous frame still in flight, drop this one.
			kittyPassthroughLog("forwardFileTransmitInline: dropped frame (async channel full)")
		}
	} else if kp.pendingGraphicsFull() {
		// The same bound as the direct path: an empty queue takes an image
		// of any size, and a backed-up one does not take another.
		kittyPassthroughLog("forwardFileTransmitInline: dropping a %d byte bitmap, %d bytes already queued",
			len(frameData), kp.pendingGraphicsBytes())
	} else {
		// First frame / static image: go through pendingOutput so
		// RefreshAllPlacements can attach the a=p in the same flush.
		kp.pendingOutput = append(kp.pendingOutput, frameData...)
	}

	kp.trackInlinePlacement(cmd, windowID, hostID, hostX, hostY,
		displayCols, displayRows, imgCols, imgRows, cursorX, scrollbackLen, cursorY, isAltScreen)
	_ = andPlace // placement is always driven by RefreshAllPlacements in inline mode
}

// trackInlinePlacement records where an inlined image sits. An existing entry
// is updated rather than replaced, so the a=p that put it there is not resent:
// re-placing an image whose bitmap was merely refreshed costs a delete and a
// place per guest frame and buys nothing.
func (kp *KittyPassthrough) trackInlinePlacement(
	cmd *vt.KittyCommand,
	windowID string,
	hostID uint32,
	hostX, hostY, displayCols, displayRows, imgCols, imgRows, cursorX, scrollbackLen, cursorY int,
	isAltScreen bool,
) {
	if kp.placements[windowID] == nil {
		kp.placements[windowID] = make(map[placementKey]*PassthroughPlacement)
	}
	if existing := kp.placements[windowID][imageKey(hostID)]; existing != nil {
		native := kp.nativeScale(cmd)
		existing.DataDirty = existing.DataDirty || existing.drawnDifferently(cmd.XOffset, cmd.YOffset, cmd.ZIndex, native)
		existing.XOffset, existing.YOffset, existing.ZIndex, existing.Native = cmd.XOffset, cmd.YOffset, cmd.ZIndex, native
		existing.Cols = displayCols
		existing.ImageCols = imgCols
		existing.Rows = imgRows
		existing.DisplayRows = displayRows
		existing.HostX = hostX
		existing.HostY = hostY
		existing.AbsoluteLine = scrollbackLen + cursorY
		existing.ImagePixelWidth = cmd.Width
		existing.ImagePixelHeight = cmd.Height
		return
	}
	kp.putPlacement(windowID, imageKey(hostID), &PassthroughPlacement{
		GuestImageID:      cmd.ImageID,
		GuestPlacementID:  cmd.PlacementID,
		HostImageID:       hostID,
		WindowID:          windowID,
		GuestX:            cursorX,
		AbsoluteLine:      scrollbackLen + cursorY,
		HostX:             hostX,
		HostY:             hostY,
		Cols:              displayCols,
		ImageCols:         imgCols,
		Rows:              imgRows,
		DisplayRows:       displayRows,
		SourceX:           cmd.SourceX,
		SourceY:           cmd.SourceY,
		SourceWidth:       cmd.SourceWidth,
		SourceHeight:      cmd.SourceHeight,
		XOffset:           cmd.XOffset,
		YOffset:           cmd.YOffset,
		ZIndex:            cmd.ZIndex,
		Virtual:           cmd.Virtual,
		Native:            kp.nativeScale(cmd),
		Hidden:            true, // RefreshAllPlacements emits a=p
		PlacedOnAltScreen: isAltScreen,
		ImagePixelWidth:   cmd.Width,
		ImagePixelHeight:  cmd.Height,
	})
}

// buildInlineChunks encodes raw image bytes as a kitty direct-transmission
// (t=d) sequence split into 4096-byte base64 chunks. Returns the complete
// byte sequence ready to write to the host.
func (kp *KittyPassthrough) buildInlineChunks(hostID uint32, format vt.KittyGraphicsFormat, compression vt.KittyGraphicsCompression, width, height int, raw []byte) []byte {
	encoded := base64.StdEncoding.EncodeToString(raw)
	const chunkSize = 4096
	var out bytes.Buffer
	for i := 0; i < len(encoded); i += chunkSize {
		end := min(i+chunkSize, len(encoded))
		chunk := encoded[i:end]
		more := end < len(encoded)

		out.WriteString("\x1b_G")
		if i == 0 {
			fmt.Fprintf(&out, "a=t,i=%d,f=%d,s=%d,v=%d,q=2", hostID, format, width, height)
			if compression == vt.KittyCompressionZlib {
				out.WriteString(",o=z")
			}
		} else {
			fmt.Fprintf(&out, "i=%d,q=2", hostID)
		}
		if more {
			out.WriteString(",m=1")
		}
		out.WriteByte(';')
		out.WriteString(chunk)
		out.WriteString("\x1b\\")
	}
	return out.Bytes()
}

// buildPlacedFrame encodes a remote video frame as a kitty transmit-AND-place
// (a=T) sequence at a fixed host position, split into 4096-byte base64 chunks.
// This is the remote-terminal video path: unlike buildInlineChunks (a=t,
// transmit only), the host displays the image at the saved cursor position when
// the final chunk lands, so a re-transmitted frame is actually repainted without
// a separate a=p that would race the render loop. The cursor is saved and
// restored around the sequence so the guest's own cursor is unaffected.
//
// cols/rows are the visible cell area and srcW/srcH the matching source-rect
// crop in pixels (0 = no crop), both resolved from remoteVideoState at write
// time so the frame lands on the pane's current content rectangle.
func buildPlacedFrame(job *remoteVideoJob, hostX, hostY, cols, rows, srcW, srcH int) []byte {
	const chunkSize = 4096
	var out bytes.Buffer
	out.WriteString("\x1b7")                           // save cursor
	fmt.Fprintf(&out, "\x1b[%d;%dH", hostY+1, hostX+1) // position (1-based)
	for i := 0; i < len(job.encoded); i += chunkSize {
		end := min(i+chunkSize, len(job.encoded))
		chunk := job.encoded[i:end]
		more := end < len(job.encoded)

		out.WriteString("\x1b_G")
		if i == 0 {
			// p=1 gives the placement a stable id so buildVideoReplace can move or
			// re-show it later with a=p (no re-transmit).
			fmt.Fprintf(&out, "a=T,i=%d,p=1,f=%d,s=%d,v=%d,q=2", job.hostID, job.format, job.width, job.height)
			if cols > 0 {
				fmt.Fprintf(&out, ",c=%d", cols)
			}
			if rows > 0 {
				fmt.Fprintf(&out, ",r=%d", rows)
			}
			if srcW > 0 && srcH > 0 {
				fmt.Fprintf(&out, ",x=0,y=0,w=%d,h=%d", srcW, srcH)
			}
			if job.compression == vt.KittyCompressionZlib {
				out.WriteString(",o=z")
			}
		} else {
			fmt.Fprintf(&out, "i=%d,q=2", job.hostID)
		}
		if more {
			out.WriteString(",m=1")
		}
		out.WriteByte(';')
		out.WriteString(chunk)
		out.WriteString("\x1b\\")
	}
	out.WriteString("\x1b8") // restore cursor
	return out.Bytes()
}

// buildVideoReplace re-places an already-transmitted self-placed video image at
// its desired host geometry using a=p, with no data re-transmit. Used to follow
// a window drag/resize and to re-show the image after an overlay closes, from
// the image data still resident on the host (the a=T carried p=1). Callers must
// hold kp.mu (st is shared state).
func buildVideoReplace(hostID uint32, st *remoteVideoState) []byte {
	cols, rows, srcW, srcH := st.showGeometry()
	var out bytes.Buffer
	out.WriteString("\x1b7")
	fmt.Fprintf(&out, "\x1b[%d;%dH", st.hostY+1, st.hostX+1)
	// C=1 for the reason placeOne carries: the default cursor policy scrolls
	// the host screen when an image sits at the bottom of a pane.
	fmt.Fprintf(&out, "\x1b_Ga=p,i=%d,p=1,C=1,q=2", hostID)
	if cols > 0 {
		fmt.Fprintf(&out, ",c=%d", cols)
	}
	if rows > 0 {
		fmt.Fprintf(&out, ",r=%d", rows)
	}
	if srcW > 0 && srcH > 0 {
		fmt.Fprintf(&out, ",x=0,y=0,w=%d,h=%d", srcW, srcH)
	}
	out.WriteString("\x1b\\\x1b8")
	return out.Bytes()
}

// forwardVirtualPlace forwards a kitty Unicode-placeholder declaration: the
// image, under the id the host knows it by, occupies a box of c by r cells.
//
// Nothing is drawn by this. The host draws the image where the guest's
// U+10EEEE cells land, and those cells reach it through the ordinary text path
// with their foreground rewritten to name the same id (see
// vt/kitty_placeholder.go). Because the position is carried by text,
// tuios does not track, reposition or clip this image at all: scrolling the
// pane scrolls the cells, and the host redraws whatever is still on screen.
//
// The id is recorded so the image can be freed when the window goes, which the
// placement teardown cannot do for an image that has no placement.
func (kp *KittyPassthrough) forwardVirtualPlace(cmd *vt.KittyCommand, windowID string) {
	// Whichever id the image reached the host under. A transmit-only command
	// (a=t, which is what an application using placeholders sends) allocates
	// its host id when it passes through, so an image the guest sent is
	// always found here. One it never sent gets a host id of its own that
	// names nothing yet, rather than the guest's id, which on the host may
	// be another pane's image.
	hostID := kp.getOrAllocateHostID(windowID, cmd.ImageID)
	kp.declareVirtualPlacement(windowID, hostID, cmd.PlacementID, cmd.Columns, cmd.Rows, cmd.ZIndex)
}

// declareVirtualPlacement queues a=p,U=1 for hostID and records the id so
// the image is freed with its window.
//
// A host that does not draw placeholder cells gets nothing. It reads a=p,U=1
// as a plain placement, since U is a key it does not know, and draws the whole
// image at its cursor and over the chrome around the pane: Konsole does
// (issue 2616). The box is still recorded. The emulator blanks the cells on
// such a host and places the image at its first cell instead, sized from that
// box (see placeholderPlacement).
func (kp *KittyPassthrough) declareVirtualPlacement(windowID string, hostID, placementID uint32, cols, rows int, z int32) {
	if kp.hostPlaceholders {
		kp.pendingOutput = append(kp.pendingOutput, buildVirtualPlace(hostID, placementID, cols, rows, z)...)
	}

	if kp.virtualImages[windowID] == nil {
		kp.virtualImages[windowID] = make(map[uint32]bool)
	}
	kp.virtualImages[windowID][hostID] = true
	kp.keepVirtualBox(windowID, hostID, placementID, cols, rows, z)

	kittyPassthroughLog("declareVirtualPlacement: hostID=%d cols=%d rows=%d winID=%s",
		hostID, cols, rows, windowID[:min(8, len(windowID))])
}

// placeholderPlaceID is the placement id an image placed from its placeholder
// cells takes when the guest named none. A fixed id makes printing the cells
// again move the one placement rather than stack another on it.
const placeholderPlaceID = 0xFFFFFFFE

// placeholderPlacement turns the emulator's place command for the first
// placeholder cell of an image into the placement of that image: sized by the
// virtual placement the guest declared, and drawn without moving the cursor.
// It reports false for an image the host was never sent, or one with no virtual
// placement. Nothing would draw it there either.
func (kp *KittyPassthrough) placeholderPlacement(cmd *vt.KittyCommand, windowID string) (*vt.KittyCommand, bool) {
	if kp.hostPlaceholders {
		return nil, false
	}
	hostID, ok := kp.imageIDMap[windowID][cmd.ImageID]
	if !ok {
		return nil, false
	}
	box, ok := kp.virtualBoxes[windowID][hostID][cmd.PlacementID]
	if !ok {
		return nil, false
	}
	placed := *cmd
	placed.Columns, placed.Rows, placed.ZIndex = box.cols, box.rows, box.z
	placed.CursorMove = 1
	if placed.PlacementID == 0 {
		placed.PlacementID = placeholderPlaceID
	}
	return &placed, true
}

// buildVirtualPlace encodes a virtual placement of hostID over cols by rows.
func buildVirtualPlace(hostID, placementID uint32, cols, rows int, z int32) []byte {
	var buf bytes.Buffer
	buf.WriteString("\x1b_Ga=p,U=1")
	fmt.Fprintf(&buf, ",i=%d", hostID)
	if placementID > 0 {
		fmt.Fprintf(&buf, ",p=%d", placementID)
	}
	if cols > 0 {
		fmt.Fprintf(&buf, ",c=%d", cols)
	}
	if rows > 0 {
		fmt.Fprintf(&buf, ",r=%d", rows)
	}
	if z != 0 {
		fmt.Fprintf(&buf, ",z=%d", z)
	}
	buf.WriteString(",q=2")
	buf.WriteString("\x1b\\")
	return buf.Bytes()
}

func (kp *KittyPassthrough) forwardPlace(
	cmd *vt.KittyCommand,
	windowID string,
	windowX, windowY int,
	contentCols, contentRows int,
	contentOffsetX, contentOffsetY int,
	cursorX, cursorY int,
	scrollbackLen int,
	isAltScreen bool,
) {
	// A virtual placement does not go anywhere. It says the image occupies a
	// box of c by r cells, and the cells of U+10EEEE the guest prints next are
	// what say where that box is drawn. Those cells are text, so they scroll,
	// clip and reflow with the rest of the pane for free, which is the whole
	// reason the protocol exists and why kitty points multiplexers at it.
	//
	// So this forwards the declaration and stops. Positioning it at the cursor
	// the way a real placement is positioned, which is what tuios did before by
	// dropping the U=1, put the image wherever the guest's cursor happened to
	// be when it declared the image, and left the placeholder cells pointing at
	// nothing.
	if cmd.Virtual {
		kp.forwardVirtualPlace(cmd, windowID)
		return
	}
	if cmd.Placeholder {
		placed, ok := kp.placeholderPlacement(cmd, windowID)
		if !ok {
			return
		}
		cmd = placed
	}

	hostX := windowX + contentOffsetX + cursorX
	hostY := windowY + contentOffsetY + cursorY

	// Get or allocate a unique host ID for this (window, guestImageID) pair
	// This prevents conflicts when multiple windows use the same guest image ID
	hostID := kp.getOrAllocateHostID(windowID, cmd.ImageID)

	contentWidth, contentHeight := contentCols, contentRows

	// Calculate image dimensions and cap to content area
	// Note: calculateImageCells returns (rows, cols) in that order
	pixelW, pixelH := kp.imagePixelsFor(windowID, cmd.ImageID, cmd.Width, cmd.Height)
	imgRows, imgCols := kp.placeCells(cmd, pixelW, pixelH)
	displayCols := imgCols
	displayRows := imgRows
	if displayCols > contentWidth && contentWidth > 0 {
		displayCols = contentWidth
	}
	if displayRows > contentHeight && contentHeight > 0 {
		displayRows = contentHeight
	}
	// An image that runs past the right or the bottom of the pane from the
	// cell it is placed at is not sent here. The caps above are the pane's
	// size, not the room left from that cell, so it would go out past the
	// pane's edge, over the border and whatever is beside it, until the refresh
	// pass replaced it. That pass crops it to the pane, so it is left to that.
	fits := (contentWidth <= 0 || cursorX+imgCols <= contentWidth) &&
		(contentHeight <= 0 || cursorY+imgRows <= contentHeight)

	// Each a=p is a placement of its own, as in kitty. With a p= the guest
	// used for this image before, it replaces that placement and takes over
	// its host ids, so the host moves it in place. Without p=, it is a new
	// one. See kitty_placement_keys.go.
	var key placementKey
	var base uint32
	var oldSlices int
	if cmd.PlacementID != 0 {
		if slot, ok := kp.guestSlot(windowID, hostID, cmd.PlacementID); ok {
			key = placementKey{hostID, slot}
			if old := kp.placements[windowID][key]; old != nil {
				base, oldSlices = old.PlacementID, old.placedSlices
			}
		}
	}
	if base == 0 {
		key = placementKey{hostID, kp.freshSlot(windowID, hostID)}
		base = kp.allocBase(windowID, hostID)
	}

	// The placement goes out now, with the guest's frame, so it is never
	// held behind the guest's next synchronized update. The refresh pass
	// that follows sends it again only if what it would draw differs (see
	// sentAsIs): sent from both, every placement went out twice per frame.
	if oldSlices > 1 {
		for i := 1; i < oldSlices; i++ {
			kp.pendingOutput = fmt.Appendf(kp.pendingOutput,
				"\x1b_Ga=d,d=i,i=%d,p=%d,q=2\x1b\\", hostID, base+uint32(i))
		}
	}
	var buf bytes.Buffer
	buf.WriteString("\x1b7") // Save cursor position
	fmt.Fprintf(&buf, "\x1b[%d;%dH", hostY+1, hostX+1)
	buf.WriteString("\x1b_G")
	// C=1 for the reason placeOne carries: the default cursor policy scrolls
	// the host screen when an image sits at the bottom of a pane.
	fmt.Fprintf(&buf, "a=p,i=%d,p=%d,C=1", hostID, base)
	// Set display dimensions to control size, unless the image is drawn at its
	// own pixels.
	sized := *cmd
	sized.Width, sized.Height = pixelW, pixelH
	native := kp.nativeScale(&sized)
	if displayCols > 0 && !native {
		fmt.Fprintf(&buf, ",c=%d", displayCols)
	}
	if displayRows > 0 && !native {
		fmt.Fprintf(&buf, ",r=%d", displayRows)
	}
	if cmd.XOffset > 0 {
		fmt.Fprintf(&buf, ",X=%d", cmd.XOffset)
	}
	if cmd.YOffset > 0 {
		fmt.Fprintf(&buf, ",Y=%d", cmd.YOffset)
	}
	if cmd.SourceX > 0 {
		fmt.Fprintf(&buf, ",x=%d", cmd.SourceX)
	}
	if cmd.SourceY > 0 {
		fmt.Fprintf(&buf, ",y=%d", cmd.SourceY)
	}
	if cmd.SourceWidth > 0 {
		fmt.Fprintf(&buf, ",w=%d", cmd.SourceWidth)
	}
	if cmd.SourceHeight > 0 {
		fmt.Fprintf(&buf, ",h=%d", cmd.SourceHeight)
	}
	if cmd.ZIndex != 0 {
		fmt.Fprintf(&buf, ",z=%d", cmd.ZIndex)
	}
	// No U=1 here: a virtual placement never reaches this far, and a real
	// placement is one tuios positions itself.
	buf.WriteString(",q=2")
	buf.WriteString("\x1b\\")
	buf.WriteString("\x1b8") // Restore cursor position

	// A command run again for a pane just restored (kitty_replay.go) is given
	// at its row, which can be in the scrollback, and before the pane has
	// its place on the screen. The refresh pass places it.
	replayed := kp.replayWin != "" && kp.replayWin == windowID
	if fits && !replayed {
		kp.pendingOutput = append(kp.pendingOutput, buf.Bytes()...)
	}

	// Store placement with both original and capped dimensions
	placement := &PassthroughPlacement{
		GuestImageID:     cmd.ImageID,
		HostImageID:      hostID,
		PlacementID:      base,
		GuestPlacementID: cmd.PlacementID,
		placedSlices:     1,
		sentAsIs:         fits && !replayed,
		// Not on the host yet, so the refresh pass places it.
		Hidden:       !fits || replayed,
		WindowID:     windowID,
		GuestX:       cursorX,
		AbsoluteLine: scrollbackLen + cursorY,
		HostX:        hostX,
		HostY:        hostY,
		Cols:         displayCols,
		ImageCols:    imgCols,     // Uncapped, so a crop can be measured against it
		Rows:         imgRows,     // Original image rows
		DisplayRows:  displayRows, // Capped for initial display
		SourceX:      cmd.SourceX,
		SourceY:      cmd.SourceY,
		SourceWidth:  cmd.SourceWidth,
		SourceHeight: cmd.SourceHeight,
		XOffset:      cmd.XOffset,
		YOffset:      cmd.YOffset,
		ZIndex:       cmd.ZIndex,
		Virtual:      cmd.Virtual,
		Native:       native,
		// The image's own pixel size, from the transmission this placement
		// refers back to. The refresh pass divides these by the cell counts
		// above to learn how many of the image's pixels one cell is worth, and
		// with nothing to divide it falls back to the host's cell size, which
		// is a different number for every guest that does not draw at exactly
		// one cell's worth of pixels per cell.
		ImagePixelWidth:  pixelW,
		ImagePixelHeight: pixelH,
		// Which screen this was placed on. Left unset, a placement made on the
		// alternate screen looked to the refresh pass like one made on the
		// normal screen, and the mismatch deleted it on the next pass.
		PlacedOnAltScreen: isAltScreen,
	}
	// Keyed by host id and slot (see kitty_placement_keys.go), never by the
	// guest's id. Keyed by the guest id, delete-by-id could not find this
	// placement (RefreshAllPlacements kept re-emitting a=p forever), and a
	// guest id equal to another image's host id overwrote that entry.
	kp.putPlacement(windowID, key, placement)
}

// placeCells is the cell size of a placement. An a=p carries no pixel size,
// and when it gives no c= or r= either, the image is drawn at its own size,
// which only the transmission that preceded it knows. Sized from the a=p
// alone, such a placement had no cells, and the refresh pass took a record
// with no cells for one with no part on screen and deleted it in the same
// flush that placed it.
func (kp *KittyPassthrough) placeCells(cmd *vt.KittyCommand, pixelW, pixelH int) (rows, cols int) {
	if cmd.Width > 0 && cmd.Height > 0 {
		return kp.calculateImageCells(cmd)
	}
	sized := *cmd
	sized.Width, sized.Height = pixelW, pixelH
	return kp.calculateImageCells(&sized)
}

// deleteAllWindowPlacements removes all placements for a window from the host
// terminal and clears the placement tracking. The images and their ids stay.
func (kp *KittyPassthrough) deleteAllWindowPlacements(windowID string) {
	kp.deleteWindowImages(windowID, false)
	kp.dropWindowPlacements(windowID)
	kp.forgetBitmaps(windowID, 0)
}

func (kp *KittyPassthrough) forwardDelete(cmd *vt.KittyCommand, windowID string) {
	kittyPassthroughLog("forwardDelete: delete=%c, imageID=%d, windowID=%s", cmd.Delete, cmd.ImageID, windowID[:min(8, len(windowID))])

	// A guest asking for anything to be deleted invalidates what we believe
	// the host holds, and a damage patch against a bitmap that is gone paints
	// nothing. Forgetting costs one extra whole frame; guessing costs the
	// image.
	kp.forgetBitmaps(windowID, 0)

	switch cmd.Delete {
	case vt.KittyDeleteAll, 0:
		kp.deleteAllWindowPlacements(windowID)

	case vt.KittyDeleteByID:
		// d=i takes the image's placements down and keeps its data, so
		// the guest may place it again by the same id. The guest's id
		// keeps naming the same host id for the same reason, and because
		// placeholder cells already stored name that host id: superfile
		// deletes an id and transmits under it again, and a new host id
		// would leave the cells it does not reprint naming nothing.
		// With p= it takes down that one placement.
		if hostID, ok := kp.imageIDMap[windowID][cmd.ImageID]; ok {
			kp.deleteImagePlacements(windowID, hostID, cmd.PlacementID)
			// A file frame sent again under the kept id is not a repeat
			// of one the host still shows.
			kp.forgetFrameHashes(windowID)
			kittyPassthroughLog("forwardDelete: deleted guestID=%d (hostID=%d)", cmd.ImageID, hostID)
		}

	case vt.KittyDeleteByIDFree:
		// d=I frees the data as well. The id mapping stays, as above.
		// With p= it takes down that one placement, and frees the data
		// once no placement of the image is left.
		if hostID, ok := kp.imageIDMap[windowID][cmd.ImageID]; ok {
			left := cmd.PlacementID != 0 && kp.deleteImagePlacements(windowID, hostID, cmd.PlacementID)
			if !left {
				for k := range kp.placements[windowID] {
					if k.host == hostID {
						kp.dropPlacement(windowID, k)
					}
				}
				kp.pendingOutput = fmt.Appendf(kp.pendingOutput, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", hostID)
			}
			if cmd.PlacementID == 0 {
				// Nothing is left on the host to free when the window goes.
				delete(kp.virtualImages[windowID], hostID)
			}
			if !left {
				// The image is gone. While other placements remain, the
				// next a=p of the image still needs its size.
				kp.forgetImagePixels(windowID, cmd.ImageID)
				kp.forgetKept(windowID, hostID)
			}
			kp.forgetFrameHashes(windowID)
			kittyPassthroughLog("forwardDelete: deleted guestID=%d (hostID=%d) with placement", cmd.ImageID, hostID)
		}

	case 'A':
		// d=A frees every image as well. Each is deleted on the host, and
		// its host id goes back for reuse. Forgetting the ids without that
		// left the images on the host for good: nothing could name them
		// any more, not even the window's close.
		kp.freeWindowImages(windowID)

	default:
		// The rest delete placements by where they are: at the cursor, in
		// a cell, a column, a row or a z-index. tuios takes every placement
		// down, which covers those, and keeps the images and their ids, so
		// the guest can place them again and the window's close still
		// frees them.
		if cmd.Delete != vt.KittyDeleteAtCell &&
			cmd.Delete != vt.KittyDeleteAtCursor &&
			cmd.Delete != vt.KittyDeleteAtCursorFree {
			kittyPassthroughLog("forwardDelete: delete type=%c (%d) takes every placement down", cmd.Delete, cmd.Delete)
		}
		kp.deleteAllWindowPlacements(windowID)
	}
}

// freeWindowImages deletes every image of a window on the host and forgets
// them, the way a guest's d=A asks.
func (kp *KittyPassthrough) freeWindowImages(windowID string) {
	kp.deleteAllWindowPlacements(windowID)
	for _, hostID := range kp.imageIDMap[windowID] {
		kp.releaseHostID(windowID, hostID)
	}
	kp.imageIDMap[windowID] = nil
	kp.forgetKept(windowID, 0)
	kp.forgetImagePixels(windowID, 0)
	kp.forgetFrameHashes(windowID)
	kp.deleteRemoteVideoImages(windowID)
	kp.deleteVirtualImages(windowID)
}

// rememberImagePixels records the pixel size a guest declared for one of its
// images, so a later a=p naming that image can be measured against the bitmap
// the host is actually holding rather than against a guess.
func (kp *KittyPassthrough) rememberImagePixels(windowID string, guestImageID uint32, w, h int) {
	if guestImageID == 0 || w <= 0 || h <= 0 {
		return
	}
	if kp.imagePixels == nil {
		kp.imagePixels = make(map[string]map[uint32][2]int)
	}
	if kp.imagePixels[windowID] == nil {
		kp.imagePixels[windowID] = make(map[uint32][2]int)
	}
	kp.imagePixels[windowID][guestImageID] = [2]int{w, h}
}

// mediumPixels is the pixel size of an image a file medium names: what the
// command states, or for a PNG, which kitty lets a guest send without s= and
// v=, what the file's header says. It is remembered for a later a=p, as the
// size of an image sent inline is. path is what kittyMediumPath resolved, and
// is empty for shared memory with no path to read.
func (kp *KittyPassthrough) mediumPixels(cmd *vt.KittyCommand, windowID, path string) (w, h int) {
	w, h = cmd.Width, cmd.Height
	if (w <= 0 || h <= 0) && cmd.Format == vt.KittyFormatPNG && path != "" {
		if pw, ph, ok := kittyMediumPNGSize(path, cmd.Offset, cmd.Size, cmd.Compression == vt.KittyCompressionZlib); ok {
			w, h = pw, ph
		}
	}
	kp.rememberImagePixels(windowID, cmd.ImageID, w, h)
	return w, h
}

// pngSize reads the width and height from the IHDR chunk of a PNG, which the
// format puts right after the 8-byte signature: bytes 16 to 24 of the file.
// data may be only the start of the image, as the first chunk of a chunked
// transmission is. With zlibbed set the PNG was compressed again for the wire
// (o=z), and only as much of it is inflated as the header needs.
func pngSize(data []byte, zlibbed bool) (w, h int, ok bool) {
	head := data
	if zlibbed {
		zr, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return 0, 0, false
		}
		defer func() { _ = zr.Close() }()
		buf := make([]byte, 24)
		if _, err := io.ReadFull(zr, buf); err != nil {
			return 0, 0, false
		}
		head = buf
	}
	if len(head) < 24 || string(head[:8]) != "\x89PNG\r\n\x1a\n" || string(head[12:16]) != "IHDR" {
		return 0, 0, false
	}
	pw := binary.BigEndian.Uint32(head[16:20])
	ph := binary.BigEndian.Uint32(head[20:24])
	// The PNG spec caps each side at 2^31-1; a value past that is no PNG.
	if pw == 0 || ph == 0 || pw > math.MaxInt32 || ph > math.MaxInt32 {
		return 0, 0, false
	}
	return int(pw), int(ph), true
}

// imagePixelsFor returns the pixel size of a guest's image, preferring what the
// placement command itself states and falling back to what the transmission
// declared. Zero means unknown, which is what a placement for an image this
// process never saw transmitted has to report.
func (kp *KittyPassthrough) imagePixelsFor(windowID string, guestImageID uint32, cmdW, cmdH int) (int, int) {
	if cmdW > 0 && cmdH > 0 {
		return cmdW, cmdH
	}
	if wh, ok := kp.imagePixels[windowID][guestImageID]; ok {
		return wh[0], wh[1]
	}
	return 0, 0
}

// forgetImagePixels drops the remembered sizes for a window, or for one image
// in it when guestImageID is non-zero.
func (kp *KittyPassthrough) forgetImagePixels(windowID string, guestImageID uint32) {
	if guestImageID == 0 {
		delete(kp.imagePixels, windowID)
		return
	}
	if byID := kp.imagePixels[windowID]; byID != nil {
		delete(byID, guestImageID)
		if len(byID) == 0 {
			delete(kp.imagePixels, windowID)
		}
	}
}

// frameHashSampleEvery is how often an image whose frames keep changing is
// hashed anyway. A stream that never repeats itself gains nothing from the
// comparison and should not pay for it on every frame, but one that stops
// moving (a video paused, a page that finished loading) has to be noticed
// without a clock to notice it with. So the check backs off to one frame in
// this many and comes straight back the moment it finds a repeat.
const frameHashSampleEvery = 16

// frameHashMissesBeforeBackoff is how many consecutive changed frames it takes
// to decide a stream is one that always changes.
const frameHashMissesBeforeBackoff = 8

// forwardFileFrameIsNew reports whether a file-backed frame differs from the
// last one sent for this image, and records it when it does.
//
// It answers yes for anything it cannot compare: an unreadable or outsized
// file, a first frame, or a frame it has chosen not to hash. Forwarding a
// frame that turns out to be identical costs one redundant redraw; dropping
// one that turns out to differ costs a pane that never updates again, so every
// uncertain case resolves the same way.
func (kp *KittyPassthrough) forwardFileFrameIsNew(
	filePath, windowID string, hostID uint32, cmd *vt.KittyCommand,
) bool {
	if cmd.ImageID == 0 {
		return true // a fresh image every time; there is nothing to compare with
	}
	if filePath == "" {
		return true // shared memory with no path to read; see kittyMediumPath
	}
	if kp.frameHashMisses == nil {
		kp.frameHashMisses = make(map[string]map[uint32]int)
	}
	if kp.frameHashMisses[windowID] == nil {
		kp.frameHashMisses[windowID] = make(map[uint32]int)
	}
	misses := kp.frameHashMisses[windowID][hostID]
	if misses >= frameHashMissesBeforeBackoff && misses%frameHashSampleEvery != 0 {
		kp.frameHashMisses[windowID][hostID] = misses + 1
		return true
	}

	// Opened once and asked about itself, rather than stat'd and then opened:
	// one lookup, and the thing described is the thing read. A path that is not
	// a plain file is refused for the reason the inline path refuses one: a
	// fifo would block here and a device would read without end.
	f, err := openKittyObject(filePath, 0)
	if err != nil {
		return true
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxPassthroughTransmitBytes {
		_ = f.Close()
		return true
	}
	if kp.frameHashBuf == nil {
		kp.frameHashBuf = make([]byte, 64*1024)
	}
	sum, err := hashFileFrame(f, cmd, kp.frameHashBuf)
	_ = f.Close()
	if err != nil {
		return true
	}

	if kp.lastFrameHash[windowID] == nil {
		kp.lastFrameHash[windowID] = make(map[uint32]uint32)
	}
	if prev, seen := kp.lastFrameHash[windowID][hostID]; seen && prev == sum {
		kp.frameHashMisses[windowID][hostID] = 0
		return false
	}
	kp.lastFrameHash[windowID][hostID] = sum
	kp.frameHashMisses[windowID][hostID] = misses + 1
	return true
}

// hashFileFrame is the checksum of a frame's bytes together with the geometry
// the guest declared for them. The geometry is folded in because the same
// pixels advertised at a different size are a different picture, and dropping
// that frame would leave the pane at the old one.
func hashFileFrame(r io.Reader, cmd *vt.KittyCommand, buf []byte) (uint32, error) {
	h := crc32.New(frameHashTable())
	var header [16]byte
	binary.LittleEndian.PutUint32(header[0:], uint32(cmd.Width))
	binary.LittleEndian.PutUint32(header[4:], uint32(cmd.Height))
	binary.LittleEndian.PutUint32(header[8:], uint32(cmd.Format))
	binary.LittleEndian.PutUint32(header[12:], uint32(cmd.Compression))
	_, _ = h.Write(header[:])
	if _, err := io.CopyBuffer(h, io.LimitReader(r, maxPassthroughTransmitBytes), buf); err != nil {
		return 0, err
	}
	return h.Sum32(), nil
}

// forgetFrameHashes drops what is remembered about a window's frames, so a
// window that goes away does not hold its checksums for the life of the
// process and a re-created image is not compared with a dead one.
func (kp *KittyPassthrough) forgetFrameHashes(windowID string) {
	delete(kp.lastFrameHash, windowID)
	delete(kp.frameHashMisses, windowID)
}

// readFrameBytes reads a frame up to the transmit cap. An object on macOS is
// rounded up to whole pages, so a frame whose size the command states is cut to
// it, or the padding would be sent as pixels.
func readFrameBytes(f io.Reader, cmd *vt.KittyCommand) ([]byte, error) {
	limit := int64(maxPassthroughTransmitBytes)
	if _, isObject := f.(shmKittyObject); isObject && cmd.Medium == vt.KittyMediumSharedMemory {
		if n, ok := kittyshm.FrameBytes(cmd); ok && n < limit {
			limit = n
		}
	}
	return io.ReadAll(io.LimitReader(f, limit))
}

// frameHashTable is CRC-32C. Go computes it with the processor's CRC32
// instruction where there is one. The checksum is only ever compared with
// another of its own.
//
// The comparison reads the whole frame on every frame of a stream, so its cost
// is one pass over the frame's memory. Measured on a 1.44 MB frame in /dev/shm,
// median of six runs: 122.5 µs with the IEEE polynomial, 111.7 µs with this
// one. Mapping the object instead of reading it saved a further 8% and was
// not taken: the guest can shrink a mapped object, and the read past its end
// is a SIGBUS.
//
// The table is made on first use. Making it sets up the instruction's tables
// too, and at package init that cost every tuios process about 0.15 ms.
var frameHashTable = sync.OnceValue(func() *crc32.Table { return crc32.MakeTable(crc32.Castagnoli) })
