package test

import (
	"bytes"
	"net"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/fipni-app/fipni/internal/config"
)

// The files for Docker and Podman keep what makes a container safe and what
// keeps its data. These tests only read them, so they run on every system;
// scripts/docker-test.sh builds the image and tries the same for real.

// The settings that docker-compose.yml may use. Another one is an error until it
// is added here, so that "privileged" or "network_mode" cannot slip in.
type composeFile struct {
	Name     string
	Services map[string]struct {
		Image           string
		ContainerName   string `yaml:"container_name"`
		Restart         string
		Ports           []string
		Environment     map[string]string
		Volumes         []string
		ReadOnly        bool     `yaml:"read_only"`
		CapDrop         []string `yaml:"cap_drop"`
		SecurityOpt     []string `yaml:"security_opt"`
		StopGracePeriod string   `yaml:"stop_grace_period"`
	}
	Volumes map[string]any
}

// imageSettings are the lines of the last part of the Dockerfile, the image itself,
// by their first word. A line that goes on after a "\" is one line.
func imageSettings(t *testing.T) map[string][]string {
	t.Helper()
	text := strings.ReplaceAll(read(t, "../Dockerfile"), "\\\n", " ")
	settings := map[string][]string{}
	for _, line := range strings.Split(text, "\n") {
		word, rest, _ := strings.Cut(line, " ")
		switch word {
		case "", "#":
			continue
		case "FROM":
			clear(settings)
		}
		settings[word] = append(settings[word], strings.TrimSpace(rest))
	}
	return settings
}

func TestTheContainerIsLockedDown(t *testing.T) {
	var compose composeFile
	decoder := yaml.NewDecoder(bytes.NewReader([]byte(read(t, "../docker-compose.yml"))))
	decoder.KnownFields(true)
	if err := decoder.Decode(&compose); err != nil {
		t.Fatal(err)
	}
	fipni, ok := compose.Services["fipni"]
	if !ok || len(compose.Services) != 1 {
		t.Fatalf("services: %+v", compose.Services)
	}
	// Only the encrypted port, and only for this computer until the person says so.
	if !slices.Equal(fipni.Ports, []string{"127.0.0.1:8766:8766"}) {
		t.Errorf("open to others: %q", fipni.Ports)
	}
	if !fipni.ReadOnly || !slices.Equal(fipni.CapDrop, []string{"ALL"}) || !slices.Equal(fipni.SecurityOpt, []string{"no-new-privileges:true"}) {
		t.Errorf("it may do more than it needs: read_only %v, cap_drop %q, security_opt %q", fipni.ReadOnly, fipni.CapDrop, fipni.SecurityOpt)
	}
	// "fipni serve" waits up to 70 seconds for running requests (stopWait).
	if fipni.StopGracePeriod != "75s" {
		t.Errorf("stop_grace_period %q: a stop could cut off a request", fipni.StopGracePeriod)
	}

	image := imageSettings(t)
	if !slices.Equal(image["FROM"], []string{"scratch"}) || len(image["RUN"]) > 0 {
		t.Errorf("the image has more in it than Fipni: FROM %q, RUN %q", image["FROM"], image["RUN"])
	}
	if len(image["USER"]) != 1 {
		t.Fatalf("USER %q", image["USER"])
	}
	user, group, _ := strings.Cut(image["USER"][0], ":")
	// A number, so that an engine can see that it is not the administrator; and
	// none that a person's account outside is likely to have.
	if n, err := strconv.Atoi(user); err != nil || n < 60000 || group != user {
		t.Errorf("it runs as %q", image["USER"][0])
	}
	for _, line := range image["COPY"] {
		if strings.Contains(line, "/usr/local/bin/") && strings.Contains(line, "--chown") {
			t.Errorf("Fipni's user could change the program: COPY %s", line)
		}
	}
	if !slices.Contains(image["COPY"], "LICENSE NOTICES /") {
		t.Errorf("the licenses are not in the image: COPY %q", image["COPY"])
	}
	if !slices.Equal(image["EXPOSE"], []string{"8766"}) {
		t.Errorf("EXPOSE %q", image["EXPOSE"])
	}
}

// Everything that must outlive the container is on the one volume: the data
// folder and, next to it, the backups (config.BackupFolder). SQLite's temporary
// files go there too: they are put in the folder that Fipni runs in when there is
// no /tmp, and in Docker there is none.
func TestTheContainersDataIsOnTheVolume(t *testing.T) {
	var compose composeFile
	if err := yaml.Unmarshal([]byte(read(t, "../docker-compose.yml")), &compose); err != nil {
		t.Fatal(err)
	}
	image := imageSettings(t)
	if len(image["VOLUME"]) != 1 {
		t.Fatalf("VOLUME %q", image["VOLUME"])
	}
	volume := image["VOLUME"][0]
	name, mounted, _ := strings.Cut(strings.Join(compose.Services["fipni"].Volumes, " "), ":")
	if _, ok := compose.Volumes[name]; !ok || mounted != volume {
		t.Errorf("docker-compose.yml puts the volume %q at %q; the image has its data at %q", name, mounted, volume)
	}
	data, _ := strings.CutPrefix(strings.Join(image["ENV"], " "), "FIPNI_DATA=")
	if path.Dir(data) != volume { // the data folder itself would put the backups next to the volume, not on it
		t.Errorf("the data is in %q: the backups would be in %q, not on the volume %s", data, data+"-backups", volume)
	}
	if !slices.Equal(image["WORKDIR"], []string{volume}) {
		t.Errorf("Fipni runs in %q, where it cannot write temporary files", image["WORKDIR"])
	}
	owned := regexp.MustCompile(`^--from=build --chown=(\S+) \S+ ` + regexp.QuoteMeta(volume) + `$`)
	if !slices.ContainsFunc(image["COPY"], func(line string) bool {
		m := owned.FindStringSubmatch(line)
		return m != nil && m[1] == image["USER"][0]
	}) {
		t.Errorf("a new volume would not belong to Fipni's user: COPY %q", image["COPY"])
	}
}

// What "docker build" may see of the folder is a list of what the image needs.
// Everything else stays out without being named, above all a data folder.
func TestTheBuildSeesOnlyTheSource(t *testing.T) {
	var rules []string
	for _, line := range strings.Split(read(t, "../.dockerignore"), "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			rules = append(rules, line)
		}
	}
	want := []string{"*", "!cmd", "!internal", "!presets", "!go.mod", "!go.sum", "!LICENSE", "!NOTICES"}
	if !slices.Equal(rules, want) {
		t.Errorf(".dockerignore: %q, want %q", rules, want)
	}
}

// Every example of an open port, in the guide and in docker-compose.yml, says at
// which address: without one, Docker opens it on every network and to the
// internet. The unencrypted port is never opened. And the two warnings that
// Fipni cannot give by itself in a container are in the guide.
func TestDockerGuideOpensNothingToEveryone(t *testing.T) {
	published := regexp.MustCompile(`(?m)(?:^\s*(?:# )?- "|-p )(\S*?)(\d+):(\d+)(?:"|\s|$)`)
	for file, warnings := range map[string][]string{
		"../docs/docker.md":     {"Never forward Fipni's port from the internet.", "Whoever can run `docker` commands on this computer can approve changes and read every secret:"},
		"../docs/es/docker.md":  {"Nunca abras el puerto de Fipni a internet en el router.", "Quien pueda ejecutar comandos `docker` en este ordenador puede aprobar cambios y leer todos los secretos:"},
		"../docker-compose.yml": {"never forward this port from the internet"},
	} {
		text := read(t, file)
		found := published.FindAllStringSubmatch(text, -1)
		if len(found) == 0 {
			t.Errorf("%s: no open port found: the pattern no longer matches", file)
		}
		for _, m := range found {
			address := net.ParseIP(strings.TrimSuffix(m[1], ":"))
			if address == nil || !config.Private(address) || m[3] != "8766" {
				t.Errorf("%s: %q opens port %s at %q", file, m[0], m[3], m[1])
			}
		}
		flat := strings.Join(strings.Fields(strings.NewReplacer("\n> ", " ", "\n      # ", " ").Replace(text)), " ")
		for _, warning := range warnings {
			if !strings.Contains(flat, warning) {
				t.Errorf("%s does not say: %s", file, warning)
			}
		}
	}
}

// The guide's helper commands run as Fipni's own user. As the administrator, a
// file that they copy or make on the volume can be one that Fipni cannot open
// (tried on 2026-12-22: it did not start).
func TestTheHelpersFilesBelongToFipni(t *testing.T) {
	user := strings.Join(imageSettings(t)["USER"], " ")
	helper := regexp.MustCompile(`(?m)^docker run .*busybox.*$`)
	for _, file := range []string{"../docs/docker.md", "../docs/es/docker.md"} {
		found := helper.FindAllString(read(t, file), -1)
		if len(found) < 3 {
			t.Errorf("%s: only %d helper commands found: the pattern no longer matches", file, len(found))
		}
		for _, command := range found {
			if !strings.Contains(command, " --user "+user+" ") {
				t.Errorf("%s: not as Fipni's user, %s: %s", file, user, command)
			}
		}
	}
}
