package lending

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
)

// deviceID hides the lender's own id and stays the same within a loan.
func deviceID(loan, equipment uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(loan, equipment[:])
}

// match finds out which devices in the project belong to the positions of a loan:
// the requested device itself, then devices of the requested type, then whatever
// was packed instead or belongs to a set. Issued devices come first, so a device
// taken instead of the reserved one is the one reported. More than requested is
// never reported.
func match(loan uuid.UUID, terms Terms, devices []lentDevice) (reported []Device, missing, extra []string) {
	open, left := make([]int, len(terms.Lines)), make([]int, len(devices))
	for i, line := range terms.Lines {
		open[i] = line.Quantity * line.Pieces
	}
	order := []int{}
	for i, device := range devices {
		left[i] = device.Quantity
		order = append(order, i)
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(min(devices[b].CheckedOut, 1), min(devices[a].CheckedOut, 1))
	})
	assign := func(fits func(Line, lentDevice) bool) {
		for i, line := range terms.Lines {
			for _, j := range order {
				if fits(line, devices[j]) {
					taken := min(open[i], left[j])
					open[i], left[j] = open[i]-taken, left[j]-taken
				}
			}
		}
	}
	assign(func(line Line, device lentDevice) bool {
		// Only the device itself; its accessories come last.
		return line.Kind == "device" && line.ID == device.EquipmentID
	})
	assign(func(line Line, device lentDevice) bool {
		return line.Kind == "type" && device.TypeID != nil && line.ID == *device.TypeID
	})
	assign(func(Line, lentDevice) bool { return true })

	reported = []Device{}
	for i, d := range devices {
		if left[i] > 0 {
			extra = append(extra, fmt.Sprintf("%d × %s", left[i], d.Name))
		}
		quantity := d.Quantity - left[i]
		if quantity < 1 {
			continue
		}
		out := min(d.CheckedOut, quantity)
		back := min(d.Returned, out)
		reported = append(reported, Device{ID: deviceID(loan, d.EquipmentID), Name: clip(d.Name, 255), Unit: clip(d.Unit, 20), Quantity: quantity,
			Barcode: clip(d.Barcode, 255), RFID: clip(d.RFID, 255), Serial: clip(d.Serial, 255), Out: out, Back: back, Damaged: min(d.Damaged, back)})
	}
	for i, line := range terms.Lines {
		if open[i] > 0 {
			missing = append(missing, fmt.Sprintf("%d × %s", open[i], line.Name))
		}
	}
	return reported, missing, extra
}

// stockNotes explain to the lender why the project and the loan differ.
func stockNotes(missing, extra []string) []string {
	notes := []string{}
	if len(missing) > 0 {
		notes = append(notes, "Im Projekt fehlt noch: "+notify.List(missing, 5)+".")
	}
	if len(extra) > 0 {
		notes = append(notes, "Im Projekt ist mehr als vereinbart, das sieht der Partner nicht: "+notify.List(extra, 5)+".")
	}
	return notes
}

// progress derives the status from what was handed over.
func progress(devices []Device, ended bool) string {
	out, back, complete := 0, 0, true
	for _, d := range devices {
		out, back = out+d.Out, back+d.Back
		complete = complete && d.Back >= d.Quantity
	}
	switch {
	case out == 0:
		return StatusConfirmed
	case back == out && (complete || ended):
		return StatusClosed
	case back > 0:
		return StatusReturning
	}
	return StatusOut
}

// moved describes a change of the handed over devices for the history.
func moved(before, after []Device) string {
	type sums struct{ out, back, damaged int }
	total := func(devices []Device) (s sums) {
		for _, d := range devices {
			s.out, s.back, s.damaged = s.out+d.Out, s.back+d.Back, s.damaged+d.Damaged
		}
		return
	}
	a, b := total(before), total(after)
	parts := []string{}
	if b.out > a.out {
		parts = append(parts, fmt.Sprintf("%d ausgegeben", b.out-a.out))
	}
	if b.back > a.back {
		parts = append(parts, fmt.Sprintf("%d zurückgenommen", b.back-a.back))
	}
	if b.damaged > a.damaged {
		parts = append(parts, fmt.Sprintf("davon %d beschädigt", b.damaged-a.damaged))
	}
	if len(parts) == 0 {
		return ""
	}
	return "Geräte: " + strings.Join(parts, ", ")
}
