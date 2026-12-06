package terminal

import "strings"

// SSH server software that offers SFTP as a rule. The SFTP check opens a
// second channel, which some switches answer by closing the whole connection
// (HP ProCurve / Aruba OS-Switch with file transfer off), so it never runs on
// connect. Instead the Terminal shows its SFTP tab from the start only when
// the server's identification line names one of these; any other server
// (switch, router or firewall software such as Cisco, Mocana, RomSShell,
// Comware or Dropbear) gets no tab until the user checks with Browse SFTP
// (owner request on 1.21.130: "SFTP tab still appearing even when not supported").
var sftpServerSoftware = []string{
	"openssh", // Linux, BSD, macOS, Windows (OpenSSH_for_Windows), Juniper, Arista, NX-OS
	"sftp",    // SFTPGo, AWS_SFTP, ProFTPD mod_sftp, this app's own server
	"flowssh", // Bitvise SSH Server
	"bitvise",
	"wodssh", // WeOnlyDo
	"crushftp",
	"serv-u",
	"maverick",
	"cerberus",
	"proftpd",
	"jscape",
	"globalscape",
	"titan",
	"syncplify",
	"filezilla",
	"xlightftpd",
	"apache-sshd", // Apache MINA SSHD (Apache SFTP servers)
}

// SFTPLikely reports whether the server's identification line ("SSH-2.0-…")
// names software that offers SFTP as a rule. It decides only whether the tab
// is offered before a check; the check itself still decides.
func SFTPLikely(version string) bool {
	v := strings.ToLower(version)
	for _, name := range sftpServerSoftware {
		if strings.Contains(v, name) {
			return true
		}
	}
	return false
}

// cleanServerVersion keeps printable ASCII of the identification line, at
// most 128 characters, so it can be shown and matched safely.
func cleanServerVersion(version string) string {
	var b strings.Builder
	for _, r := range version {
		if b.Len() >= 128 {
			break
		}
		if r >= 0x20 && r < 0x7f {
			b.WriteRune(r)
		}
	}
	return b.String()
}
