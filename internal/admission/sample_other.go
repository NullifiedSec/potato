//go:build !linux

package admission

func systemSample() Sample { return Sample{Headroom: -1} }
