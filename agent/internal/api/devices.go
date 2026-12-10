package api

import (
	"log/slog"
	"net/http"

	"github.com/heeo-dev/askorus/agent/internal/devices"
	"github.com/heeo-dev/askorus/agent/internal/made"
	"github.com/heeo-dev/askorus/agent/internal/uploads"
)

// DeviceRevoker is the part of the device store that can drop a device.
type DeviceRevoker interface {
	Revoke(idOrName string) (devices.Device, error)
}

// Forget disconnects a paired device. Every side does it with this (#87):
// the phone itself (DELETE /v1/devices/self), and on the PC `devices
// revoke`, the taskbar icon and the setup window. The device's record goes
// first, so its token stops working even when a photo cannot be deleted;
// then the photos it sent and the pictures the AIs made for it (#14).
// Uploads and Made are nil where the agent keeps none (photos off, or a
// command that is not the running agent: the running agent then drops them
// when it sees the device is gone, watchRevoked in serve).
type Forget struct {
	Devices DeviceRevoker
	Uploads *uploads.Store
	Made    *made.Store
	Logger  *slog.Logger
}

// Revoke removes the device with that id or exact name and its photos.
// An error means the device is still paired; photos that cannot be deleted
// now go to the log only.
func (f Forget) Revoke(idOrName string) (devices.Device, error) {
	d, err := f.Devices.Revoke(idOrName)
	if err != nil {
		return d, err
	}
	f.DropPhotos(d.ID)
	return d, nil
}

// DropPhotos deletes the photos of device id that the agent keeps; the
// other devices' stay. A photo that cannot be deleted now is tried again by
// the store's sweep, and the log says only how many (no PC paths).
func (f Forget) DropPhotos(id string) {
	left := 0
	if f.Uploads != nil {
		left += f.Uploads.DropOwner(id) // its photos go with it (#14)
	}
	if f.Made != nil {
		left += f.Made.DropOwner(id) // and the pictures the AIs made for it
	}
	if left > 0 && f.Logger != nil {
		f.Logger.Warn("photos of a disconnected device not deleted yet; the sweep tries again", "device", id, "left", left)
	}
}

// forgetSelf is DELETE /v1/devices/self: the phone unpairs itself, so the
// token it is about to forget stops working on the PC too.
func (s *Server) forgetSelf(w http.ResponseWriter, r *http.Request) {
	rv, ok := s.o.Devices.(DeviceRevoker)
	id := deviceOf(r)
	if !ok || id == "" {
		writeError(w, http.StatusNotImplemented, CodeNotSupported, "devices cannot be removed here")
		return
	}
	f := Forget{Devices: rv, Uploads: s.o.Uploads, Made: s.o.Made, Logger: s.o.Logger}
	if _, err := f.Revoke(id); err != nil {
		if s.o.Logger != nil {
			s.o.Logger.Warn("unpair failed", "device", id)
		}
		writeError(w, http.StatusInternalServerError, CodeInternal, "could not remove the device")
		return
	}
	if s.o.Logger != nil {
		s.o.Logger.Info("device unpaired itself", "device", id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"deviceId": id, "removed": true})
}
