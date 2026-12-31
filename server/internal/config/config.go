package config

import (
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config holds every setting the program has today.
type Config struct {
	// Listen is ":8080" by default: port 8080 on every address of this machine.
	Listen string
	// DataDir is "/data" by default. Load does not check it. store.Open does, when the server starts.
	DataDir string
	// Cache sets how much disk space book copies may use.
	Cache Cache
	// BackupKeep is the number of daily database copies to keep. Zero turns them off.
	BackupKeep int
	// TrustedProxies are the reverse proxies of the owner. Only they may say who the real visitor is. It is nil without a proxy.
	TrustedProxies []netip.Prefix

	// Libraries is nil without a settings file.
	Libraries []Library
	// Storages has the cloud and network drives by name.
	Storages map[string]Storage
	// LibraryRoots are the folders below which libraries can be made in the browser. "/library" by default.
	LibraryRoots []string
	// Scan is when folders are scanned by themselves. The zero value means never. A storage can have its own time.
	Scan Schedule
}

// fileConfig is the shape of the YAML file. A key with no field here is refused.
type fileConfig struct {
	Server struct {
		Listen         string   `yaml:"listen"`
		TrustedProxies []string `yaml:"trusted_proxies"`
	} `yaml:"server"`
	Data struct {
		Dir string `yaml:"dir"`
	} `yaml:"data"`
	Backup struct {
		Keep yaml.Node `yaml:"keep"`
	} `yaml:"backup"`
	Cache        fileCache              `yaml:"cache"`
	LibraryRoots []string               `yaml:"library_roots"`
	Libraries    []fileLibrary          `yaml:"libraries"`
	Storages     map[string]fileStorage `yaml:"storages"`
	// Scan is nil when the file does not have the line. A pointer can tell that from an empty text, which is a mistake.
	Scan *string `yaml:"scan"`
}

const trustedProxiesEnv = "ALMAGEST_SERVER_TRUSTED_PROXIES"

// DefaultBackupKeep is used when backup.keep is left out.
const DefaultBackupKeep = 7

// known is every variable this program reads. The error message prints it in this order.
var known = []string{"ALMAGEST_CONFIG", "ALMAGEST_DATA_DIR", "ALMAGEST_SERVER_LISTEN", trustedProxiesEnv}

// Load returns the settings. The default comes first, the file replaces it, the environment replaces both.
// With listen ":9090" in the file and ALMAGEST_SERVER_LISTEN=":7070", Listen is ":7070".
func Load() (Config, error) {
	if err := checkEnvironment(); err != nil {
		return Config{}, err
	}

	cfg := Config{Listen: ":8080", DataDir: "/data", LibraryRoots: []string{"/library"}, Cache: defaultCache(), BackupKeep: DefaultBackupKeep}
	path := os.Getenv("ALMAGEST_CONFIG")
	// ownRoots is true when the file has the line library_roots. The default needs no check, and on Windows it would fail.
	ownRoots := false

	// Getenv returns "" both for a variable that is not set and for one that is set to nothing.
	// Each != "" below therefore treats an empty variable as not set.
	if path != "" {
		file, err := readFile(path)

		if err != nil {
			return Config{}, err
		}

		if file.LibraryRoots != nil {
			cfg.LibraryRoots = file.LibraryRoots
			ownRoots = true
		}

		if file.Server.Listen != "" {
			cfg.Listen = file.Server.Listen
		}

		if file.Data.Dir != "" {
			cfg.DataDir = file.Data.Dir
		}

		if err := cfg.Cache.load(file.Cache); err != nil {
			return Config{}, fmt.Errorf("%s: %w", path, err)
		}

		if keep := file.Backup.Keep; keep.Kind != 0 {
			if keep.ShortTag() != "!!int" || keep.Decode(&cfg.BackupKeep) != nil || cfg.BackupKeep < 0 || cfg.BackupKeep > 1000 {
				return Config{}, fmt.Errorf("%s: backup.keep must be a whole number from 0 to 1000", path)
			}
		}

		cfg.TrustedProxies, err = parseTrustedProxies("server.trusted_proxies", file.Server.TrustedProxies)

		if err != nil {
			return Config{}, fmt.Errorf("%s: %w", path, err)
		}

		if err := cfg.loadLibraries(file); err != nil {
			return Config{}, fmt.Errorf("%s: %w", path, err)
		}
	}

	if v := os.Getenv("ALMAGEST_SERVER_LISTEN"); v != "" {
		cfg.Listen = v
	}

	if v := os.Getenv("ALMAGEST_DATA_DIR"); v != "" {
		cfg.DataDir = v
	}

	if v := os.Getenv(trustedProxiesEnv); v != "" {
		proxies, err := parseTrustedProxies(trustedProxiesEnv, strings.Split(v, ","))

		if err != nil {
			return Config{}, err
		}

		// The variable replaces the list of the file. It does not add to it.
		cfg.TrustedProxies = proxies
	}

	// The data folder is known only now, because its variable wins over the file.
	if ownRoots {
		if err := checkRoots(cfg.LibraryRoots, cfg.DataDir); err != nil {
			return Config{}, fmt.Errorf("%s: %w", path, err)
		}
	}

	return cfg, nil
}

// checkRoots keeps the browser away from the data folder. A library there would list the database, and covers would become books.
func checkRoots(roots []string, dataDir string) error {
	for i, root := range roots {
		if !filepath.IsAbs(root) {
			return fmt.Errorf("library_roots: %q is not a full path", root)
		}

		roots[i] = filepath.Clean(root)

		if FolderInside(roots[i], dataDir) || FolderInside(dataDir, roots[i]) {
			return fmt.Errorf("library_roots: %q and the data folder %q lie in each other", root, dataDir)
		}
	}

	return nil
}

// parseTrustedProxies reads "172.18.0.2" as the range 172.18.0.2/32, which has one address, and "172.18.0.5/16" as 172.18.0.0/16.
// setting is the name for the error message.
func parseTrustedProxies(setting string, entries []string) ([]netip.Prefix, error) {
	var proxies []netip.Prefix

	for _, entry := range entries {
		// "10.0.0.1, 10.0.0.2" in the variable gives the entries "10.0.0.1" and " 10.0.0.2".
		text := strings.TrimSpace(entry)

		if addr, err := netip.ParseAddr(text); err == nil && addr.Zone() == "" {
			// "::ffff:10.0.0.1" becomes "10.0.0.1", so BitLen gives 32.
			addr = addr.Unmap()
			proxies = append(proxies, netip.PrefixFrom(addr, addr.BitLen()))
			continue
		}

		prefix, err := netip.ParsePrefix(text)

		if err != nil || prefix.Addr().Is4In6() {
			return nil, fmt.Errorf("%s entry %q is not an address such as 172.18.0.2 or a range such as 172.18.0.0/16", setting, entry)
		}

		// "0.0.0.0/0" means every address there is.
		if prefix.Bits() == 0 {
			return nil, fmt.Errorf("%s entry %q trusts everybody", setting, entry)
		}

		proxies = append(proxies, prefix.Masked())
	}

	return proxies, nil
}

// checkEnvironment refuses a variable such as ALMAGEST_DATA_DIRR.
// Ignoring it would save the data in /data while the owner believes it is somewhere else.
func checkEnvironment() error {
	// unknown stays nil when every name is known. len(nil) is 0.
	var unknown []string

	for _, item := range os.Environ() {
		// item is "ALMAGEST_DATA_DIR=/data". Cut splits at the first "=", so name is "ALMAGEST_DATA_DIR".
		// The value is dropped here and never printed. It could be a password under a wrong name.
		name, _, _ := strings.Cut(item, "=")

		if strings.HasPrefix(name, "ALMAGEST_") && !slices.Contains(known, name) && !fromKubernetes(name) {
			unknown = append(unknown, name)
		}
	}

	if len(unknown) == 0 {
		return nil
	}

	// The system lists variables in no fixed order. Sorted, the message is the same every time.
	slices.Sort(unknown)

	return fmt.Errorf("unknown setting %s in the environment. Known settings: %s", strings.Join(unknown, ", "), strings.Join(known, ", "))
}

// fromKubernetes reports names that Kubernetes adds by itself when a service is called "almagest".
// Examples are ALMAGEST_SERVICE_HOST and ALMAGEST_PORT_8080_TCP. The owner did not type them.
func fromKubernetes(name string) bool {
	return name == "ALMAGEST_SERVICE_HOST" ||
		name == "ALMAGEST_SERVICE_PORT" || strings.HasPrefix(name, "ALMAGEST_SERVICE_PORT_") ||
		name == "ALMAGEST_PORT" || strings.HasPrefix(name, "ALMAGEST_PORT_")
}

// readFile reads the YAML file. Every field it does not mention stays "".
func readFile(path string) (fileConfig, error) {
	file, err := os.Open(path)

	if err != nil {
		return fileConfig{}, fmt.Errorf("cannot read the settings file named by ALMAGEST_CONFIG: %w", err)
	}

	defer file.Close()

	// KnownFields(true) makes Decode fail on a key that fileConfig does not have. Without it, the key is skipped.
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)

	var cfg fileConfig

	// io.EOF means there was nothing to read: an empty file, or only comments. The defaults then stay.
	if err := decoder.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return fileConfig{}, fileError(path, err)
	}

	// In YAML a line "---" starts a second document. Decode reads one document per call, so the rest
	// of the file would be ignored without a word. A yaml.Node accepts any content, and io.EOF is the good answer.
	var rest yaml.Node

	err = decoder.Decode(&rest)

	if err == nil {
		return fileConfig{}, fmt.Errorf("%s: only one YAML document is allowed. Remove the line \"---\" between settings", path)
	}

	if !errors.Is(err, io.EOF) {
		return fileConfig{}, fileError(path, err)
	}

	return cfg, nil
}

// fileError puts the file name in front and removes Go type names, which mean nothing to an owner.
func fileError(path string, err error) error {
	var typeErr *yaml.TypeError

	// Other errors, such as a missing bracket, already read "yaml: line 3: ...".
	if !errors.As(err, &typeErr) {
		return fmt.Errorf("%s: %w", path, err)
	}

	// messages has one entry for each mistake, so the owner can fix them all at once.
	messages := make([]string, 0, len(typeErr.Errors))

	for _, message := range typeErr.Errors {
		// "line 2: field lisen not found in type struct {...}" becomes `line 2: unknown setting "lisen"`.
		if before, _, ok := strings.Cut(message, " not found in type "); ok {
			line, name, _ := strings.Cut(before, ": field ")
			message = fmt.Sprintf("%s: unknown setting %q", line, name)
		} else {
			// "line 2: cannot unmarshal !!seq into string" becomes "line 2: cannot unmarshal !!seq".
			message, _, _ = strings.Cut(message, " into ")
		}

		messages = append(messages, message)
	}

	return fmt.Errorf("%s: %s", path, strings.Join(messages, "; "))
}
