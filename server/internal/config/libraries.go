package config

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/7DedSins/Almagest/server/internal/format"
	"github.com/7DedSins/Almagest/server/internal/source"
	"gopkg.in/yaml.v3"
)

// This file reads the libraries from the settings file and checks them. A mistake stops the start with a message that says what is wrong:
// a guess could list the wrong books.

// Library is one collection, for example "Novels", with its folders.
type Library struct {
	ID, Name  string
	SortBy    string
	Kind      format.Kind
	TextFiles bool
	Folders   []Folder
}

// Folder is one folder with books.
type Folder struct {
	// ID is "novels" for the folder without an id and "novels/disk" for the folder with the id "disk". The catalog knows the files under this id,
	// so the first folder keeps its files when a second one is added later.
	ID      string
	Path    string
	Storage string // "" for an ordinary disk, else a name from Config.Storages.
}

// Storage is a cloud or network drive. Folders on the same storage share the limits of one mountio.Door.
type Storage struct {
	Profile string // source.ProfileSlow, or source.ProfileLocal for "speed: fast".
	Type    string // The kind of storage that must be there, for example "fuse.rclone". "" accepts every kind.
	// Scan is nil when omitted. An explicit "off" points to a zero Schedule.
	Scan *Schedule
}

// ScheduleOf gives the time for one folder: the one of its storage if there is one, else the one for all.
func (c Config) ScheduleOf(f Folder) Schedule {
	if storage := c.Storages[f.Storage]; storage.Scan != nil {
		return *storage.Scan
	}

	return c.Scan
}

// fileLibrary and fileStorage are the shapes in the YAML file. The types above are the checked result.
type fileLibrary struct {
	ID        string      `yaml:"id"`
	Name      string      `yaml:"name"`
	Kind      string      `yaml:"kind"`
	SortBy    yaml.Node   `yaml:"sort_by"`
	TextFiles bool        `yaml:"text_files"`
	Folders   fileFolders `yaml:"folders"`
}

type fileStorage struct {
	Speed string `yaml:"speed"`
	Type  string `yaml:"type"`
	Scan  string `yaml:"scan"`
}

type fileFolders []Folder

// UnmarshalYAML is called by the YAML package for the list of folders.
func (folders *fileFolders) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.SequenceNode {
		for _, item := range node.Content {
			if item.Kind == yaml.AliasNode {
				item = item.Alias
			}

			// YAML normally skips null entries without calling a folder's UnmarshalYAML.
			if item.ShortTag() == "!!null" {
				return invalidFolder(item.Line)
			}
		}
	}

	type plainFolders fileFolders

	return node.Decode((*plainFolders)(folders))
}

func invalidFolder(line int) error {
	return &yaml.TypeError{Errors: []string{fmt.Sprintf("line %d: a folder is a path, or a mapping with path", line)}}
}

// UnmarshalYAML accepts both ways to write a folder: only its path, or a mapping with path, id and storage.
func (f *Folder) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode && node.ShortTag() == "!!str" {
		*f = Folder{Path: node.Value}

		return nil
	}

	if node.Kind != yaml.MappingNode {
		return invalidFolder(node.Line)
	}

	// Content alternates keys and values, for example "path", "/library", "id", "disk". The YAML package does not refuse unknown keys
	// below a function like this one, so it is done here.
	for i := 0; i < len(node.Content); i += 2 {
		key := node.Content[i]

		switch key.Value {
		case "id", "path", "storage":
		default:
			return &yaml.TypeError{Errors: []string{fmt.Sprintf("line %d: field %s not found in type folder", key.Line, key.Value)}}
		}
	}

	// plainFolder has the same fields but no UnmarshalYAML, so Decode reads id, path and storage directly.
	type plainFolder Folder

	return node.Decode((*plainFolder)(f))
}

// loadLibraries checks everything about libraries. The first mistake ends it.
func (c *Config) loadLibraries(file fileConfig) error {
	var err error
	c.Storages, err = readStorages(file.Storages)

	if err != nil {
		return err
	}

	seen := make(map[string]bool)

	for i, setting := range file.Libraries {
		if setting.ID == "" {
			return fmt.Errorf("library %d has no id", i+1)
		}

		if err := checkSettingID("library id", setting.ID); err != nil {
			return err
		}

		if seen[setting.ID] {
			return fmt.Errorf("two libraries have the id %q", setting.ID)
		}

		seen[setting.ID] = true
		library, err := setting.library(c.Storages)

		if err != nil {
			return err
		}

		c.Libraries = append(c.Libraries, library)
	}

	if file.Scan != nil {
		c.Scan, err = ParseSchedule(*file.Scan)

		if err != nil {
			return fmt.Errorf("scan: %w", err)
		}
	}

	return nil
}

// library checks one library and gives its final form.
func (setting fileLibrary) library(storages map[string]Storage) (Library, error) {
	library := Library{ID: setting.ID, Name: setting.Name, TextFiles: setting.TextFiles}

	if library.Name == "" {
		library.Name = library.ID
	}

	switch setting.Kind {
	case "ebooks":
		library.Kind = format.Ebook
	case "audiobooks":
		library.Kind = format.Audiobook
	default:
		return Library{}, fmt.Errorf("library %q: kind must be ebooks or audiobooks, not %q", library.ID, setting.Kind)
	}

	library.SortBy = "folders"

	if setting.SortBy.Kind != 0 {
		if setting.SortBy.ShortTag() != "!!str" {
			return Library{}, fmt.Errorf("library %q: sort_by must be folders or books", library.ID)
		}

		switch setting.SortBy.Value {
		case "folders", "books":
			library.SortBy = setting.SortBy.Value
		default:
			return Library{}, fmt.Errorf("library %q: sort_by must be folders or books", library.ID)
		}
	}

	if len(setting.Folders) == 0 {
		return Library{}, fmt.Errorf("library %q has no folders", library.ID)
	}

	seen := make(map[string]bool)

	for _, folder := range setting.Folders {
		if err := library.addFolder(folder, seen, storages); err != nil {
			return Library{}, err
		}
	}

	return library, nil
}

// addFolder checks one folder and adds it. seen has the ids of the folders before it, "" for the one without an id.
func (l *Library) addFolder(folder Folder, seen map[string]bool, storages map[string]Storage) error {
	if folder.ID != "" {
		if err := checkSettingID("folder id", folder.ID); err != nil {
			return err
		}
	}

	if folder.Path == "" {
		return fmt.Errorf("library %q: a folder has no path", l.ID)
	}

	if !filepath.IsAbs(folder.Path) {
		return fmt.Errorf("library %q: folder %q must be a full path", l.ID, folder.Path)
	}

	if seen[folder.ID] {
		if folder.ID == "" {
			return fmt.Errorf("library %q has two folders without an id. Leave the old one as it is and give the new one an id, for example %q", l.ID, "id: disk")
		}

		return fmt.Errorf("library %q has two folders with the id %q", l.ID, folder.ID)
	}

	seen[folder.ID] = true
	// "/a/./b" and "/a/b" have the same cleaned path.
	folder.Path = filepath.Clean(folder.Path)

	for _, other := range l.Folders {
		if FolderInside(folder.Path, other.Path) {
			return folderOverlap(l.ID, folder.Path, other.Path)
		}

		if FolderInside(other.Path, folder.Path) {
			return folderOverlap(l.ID, other.Path, folder.Path)
		}
	}

	if _, ok := storages[folder.Storage]; folder.Storage != "" && !ok {
		return fmt.Errorf("library %q: there is no storage %q under storages", l.ID, folder.Storage)
	}

	// An unnamed folder in "novels" keeps "novels". A folder named "disk" gets "novels/disk".
	if folder.ID == "" {
		folder.ID = l.ID
	} else {
		folder.ID = l.ID + "/" + folder.ID
	}

	l.Folders = append(l.Folders, folder)

	return nil
}

// FolderInside tells whether path is parent itself or lies below it.
func FolderInside(path, parent string) bool {
	// From "/a/b" to "/a/bc", Rel gives "../bc". From "/a/b" to itself, Rel gives ".".
	relative, err := filepath.Rel(parent, path)

	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func folderOverlap(libraryID, inner, outer string) error {
	return fmt.Errorf("library %q: folder %q lies inside %q. Every book would be listed twice", libraryID, inner, outer)
}

// readStorages checks the storages by name. A map has no order, so the names are sorted: the same mistake always gives the same message.
func readStorages(settings map[string]fileStorage) (map[string]Storage, error) {
	if len(settings) == 0 {
		return nil, nil
	}

	names := make([]string, 0, len(settings))

	for name := range settings {
		names = append(names, name)
	}

	slices.Sort(names)
	storages := make(map[string]Storage, len(settings))

	for _, name := range names {
		if err := checkSettingID("storage name", name); err != nil {
			return nil, err
		}

		storage, err := settings[name].storage()

		if err != nil {
			return nil, fmt.Errorf("storage %q: %w", name, err)
		}

		storages[name] = storage
	}

	return storages, nil
}

func (setting fileStorage) storage() (Storage, error) {
	storage := Storage{Type: setting.Type}

	switch setting.Speed {
	case "", "slow":
		storage.Profile = source.ProfileSlow
	case "fast":
		storage.Profile = source.ProfileLocal
	default:
		return Storage{}, fmt.Errorf("speed must be slow or fast, not %q", setting.Speed)
	}

	if strings.ContainsAny(setting.Type, " /") {
		return Storage{}, fmt.Errorf("type %q is not a kind of storage. An example is fuse.rclone", setting.Type)
	}

	if setting.Scan != "" {
		scan, err := ParseSchedule(setting.Scan)

		if err != nil {
			return Storage{}, err
		}

		storage.Scan = &scan
	}

	return storage, nil
}

func checkSettingID(label, id string) error {
	if validSettingID(id) {
		return nil
	}

	return fmt.Errorf("%s %q may only have a-z, 0-9 and %q, at most 40 characters", label, id, "-")
}

// validSettingID allows only simple ids, because people type them in the command "almagest scan novels".
func validSettingID(id string) bool {
	if len(id) == 0 || len(id) > 40 || id[0] == '-' {
		return false
	}

	for _, char := range id {
		if char != '-' && (char < 'a' || char > 'z') && (char < '0' || char > '9') {
			return false
		}
	}

	return true
}
