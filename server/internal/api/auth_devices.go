package api

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"

	"pavilion/server/internal/devices"
	"pavilion/server/internal/identity"
)

func (a *authHandlers) devices(w http.ResponseWriter, r *http.Request) error {
	p := caller(r)
	list, err := devices.List(r.Context(), a.db.Read(), p.UserID)
	if err != nil {
		return err
	}
	var out struct {
		Devices []*externalDevice `json:"devices"`
	}
	for _, d := range list {
		out.Devices = append(out.Devices, deviceView(d, p.DeviceID))
	}
	return WriteJSON(w, http.StatusOK, out)
}

func (a *authHandlers) addDevice(w http.ResponseWriter, r *http.Request) error {
	var in deviceRegistration
	if err := in.read(w, r); err != nil {
		return err
	}
	p := caller(r)
	cookie, err := a.auth.AddDevice(r.Context(), p, in.CurrentAuthKey, in.VaultVersion, in.Device.device(), ClientIP(r))
	if err != nil {
		return err
	}
	setDeviceCookie(w, p.UserID, cookie)
	return a.writeSession(w, r, p.UserID, p.SessionID, in.Device.ID, false)
}

func (a *authHandlers) removeDevice(w http.ResponseWriter, r *http.Request) error {
	p, id := caller(r), r.PathValue("id")
	if err := a.db.Write(r.Context(), func(tx *sql.Tx) error {
		if err := identity.Recheck(r.Context(), tx, p); err != nil {
			return err
		}
		return devices.Remove(r.Context(), tx, p.UserID, id, ClientIP(r))
	}); err != nil {
		return err
	}
	if id == p.DeviceID {
		setCookie(w, sessionCookie, "", 0)
		setDeviceCookie(w, p.UserID, "")
	}
	return noContent(w, nil)
}

// unlockVault hands the sealed vault to a session without a device, e.g. after a passkey login.
func (a *authHandlers) unlockVault(w http.ResponseWriter, r *http.Request) error {
	authKey, err := readAuthKey(w, r)
	if err != nil {
		return err
	}
	p := caller(r)
	if _, err := a.auth.ProvePassword(r.Context(), p, authKey, ClientIP(r)); err != nil {
		return err
	}
	return a.writeSession(w, r, p.UserID, p.SessionID, p.DeviceID, true)
}

type nodeKeyView struct {
	ID          string `json:"id"`
	KeyEnvelope Bytes  `json:"key_envelope"`
}

func (a *authHandlers) vaultKeys(w http.ResponseWriter, r *http.Request) error {
	return a.sendSpooled(w, r, func(ctx context.Context, out io.Writer) error {
		buf := bufio.NewWriter(out)
		var separator, end string // end closes the list before
		if err := devices.VaultKeys(ctx, a.db, caller(r).UserID, func(version int64, safes []devices.SafeHeader) error {
			headers := make([]safeHeaderView, len(safes))
			for i, s := range safes {
				headers[i] = safeHeaderView{s.ID, s.Header}
			}
			list, err := json.Marshal(headers)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(buf, `{"version":%d,"safes":%s`, version, list)
			return err
		}, func(name string) error {
			_, err := fmt.Fprintf(buf, `%s,%q:[`, end, name)
			end, separator = "]", ""
			return err
		}, func(id string, envelope []byte) error {
			buf.WriteString(separator)
			separator = ","
			return json.MarshalWrite(buf, nodeKeyView{id, envelope})
		}); err != nil {
			return err
		}
		buf.WriteString("]}")
		return buf.Flush()
	})
}
