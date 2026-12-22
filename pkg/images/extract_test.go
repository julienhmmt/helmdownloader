package images

// Extract returns the images of sources, all scanned alike.
func Extract(sources ...string) []Image {
	found, _ := ExtractChecked(sources...)
	return found
}

// ExtractChecked is Extract that also describes the skipped documents.
func ExtractChecked(sources ...string) ([]Image, []string) {
	seen, skipped := scanSources(sources...)
	return sortedImages(seen), skipped
}
