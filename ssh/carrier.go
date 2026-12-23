package ssh

import (
	"slices"

	"github.com/deploykitdev/deploykit"
	"golang.org/x/crypto/ssh"
)

func reportedCarriers(cs []carrier) []deploykit.CarrierStatus {
	var out []deploykit.CarrierStatus
	for _, c := range cs {
		name := deploykit.Carrier(c.Name)
		if !name.Valid() || slices.ContainsFunc(out, func(o deploykit.CarrierStatus) bool { return o.Carrier == name }) {
			continue
		}
		st := deploykit.CarrierStatus{Carrier: name, Available: c.Available}
		if !c.Available {
			st.Problem = carrierProblem(c.Problem)
		}
		out = append(out, st)
	}
	return out
}

func carrierProblem(code string) *deploykit.Error {
	switch code {
	case problemNoURL:
		return deploykit.Errorf(deploykit.ECONFLICT, "There's no address of deploykit's that the server can reach.")
	case problemUnreachable:
		return deploykit.Errorf(deploykit.ECONFLICT, "The server can't reach deploykit's address.")
	case problemNotConfigured:
		return deploykit.Errorf(deploykit.ECONFLICT, "It's turned off.")
	case problemListenFailed:
		return deploykit.Errorf(deploykit.ECONFLICT, "The agent couldn't listen on its port.")
	case problemNotInstalled:
		return deploykit.Errorf(deploykit.ECONFLICT, "The installer hasn't set it up.")
	case problemSSHDInvalid:
		return deploykit.Errorf(deploykit.ECONFLICT, "The server's sshd config has an error.")
	case problemSSHDUnread:
		return deploykit.Errorf(deploykit.ECONFLICT, "The installer couldn't read the server's sshd config.")
	case problemDropInIgnored:
		return deploykit.Errorf(deploykit.ECONFLICT, "An earlier Match or Include in the server's sshd config overrides deploykit's.")
	case problemPubkeyOff:
		return deploykit.Errorf(deploykit.ECONFLICT, "The server's sshd config turns off key logins for the user deploykit.")
	case problemAllowUsers:
		return deploykit.Errorf(deploykit.ECONFLICT, "The server's sshd config leaves the user deploykit out of AllowUsers.")
	case problemDenyUsers:
		return deploykit.Errorf(deploykit.ECONFLICT, "The server's sshd config names the user deploykit in DenyUsers.")
	case problemAllowGroups:
		return deploykit.Errorf(deploykit.ECONFLICT, "The server's sshd config leaves the group deploykit out of AllowGroups.")
	}
	return deploykit.Errorf(deploykit.ECONFLICT, "The server's agent can't use it.")
}

func withCarrier(cs []deploykit.CarrierStatus, c deploykit.CarrierStatus) []deploykit.CarrierStatus {
	out := []deploykit.CarrierStatus{}
	for _, name := range []deploykit.Carrier{deploykit.CarrierDirect, deploykit.CarrierSSH, deploykit.CarrierListen} {
		if name == c.Carrier {
			out = append(out, c)
			continue
		}
		if i := slices.IndexFunc(cs, func(o deploykit.CarrierStatus) bool { return o.Carrier == name }); i >= 0 {
			out = append(out, cs[i])
		}
	}
	return out
}

func sameCarriers(a, b []deploykit.CarrierStatus) bool {
	return slices.EqualFunc(a, b, func(x, y deploykit.CarrierStatus) bool {
		return x.Carrier == y.Carrier && x.Available == y.Available && (x.Problem == nil) == (y.Problem == nil) &&
			(x.Problem == nil || x.Problem.Text == y.Problem.Text)
	})
}

func keyIs(authorized string, k ssh.PublicKey) bool {
	pk, err := parseKey(authorized)
	return err == nil && sameKey(pk, k)
}
