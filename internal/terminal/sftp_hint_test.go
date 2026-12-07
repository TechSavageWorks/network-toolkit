package terminal

import "testing"

func TestSFTPLikelyNamesSFTPServerSoftwareOnly(t *testing.T) {
	for version, want := range map[string]bool{
		"SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13":   true,
		"SSH-2.0-OpenSSH_for_Windows_9.5":          true,
		"SSH-2.0-SFTPGo_2.6.0":                     true,
		"SSH-2.0-AWS_SFTP_1.1":                     true,
		"SSH-2.0-mod_sftp":                         true,
		"SSH-2.0-NetworkToolkitSFTP":               true,
		"SSH-2.0-9.99 FlowSsh: Bitvise SSH Server": true,
		"SSH-2.0-Cisco-1.25":                       false,
		"SSH-2.0-Mocana SSH 6.3":                   false,
		"SSH-1.99-RomSShell_4.62":                  false,
		"SSH-2.0-Comware-7.1.064":                  false,
		"SSH-2.0-dropbear_2022.83":                 false,
		"SSH-2.0-Go":                               false,
		"":                                         false,
	} {
		if got := SFTPLikely(version); got != want {
			t.Errorf("%q: got %v", version, got)
		}
	}
}

func TestCleanServerVersionKeepsPrintableASCII(t *testing.T) {
	long := "SSH-2.0-"
	for len(long) < 300 {
		long += "x"
	}
	if got := cleanServerVersion(long); len(got) != 128 {
		t.Fatalf("length %d", len(got))
	}
	if got := cleanServerVersion("SSH-2.0-A\x1b[31m\x00B\r\n"); got != "SSH-2.0-A[31mB" {
		t.Fatalf("%q", got)
	}
}
