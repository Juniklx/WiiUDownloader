module github.com/Juniklx/WiiUDownloader/android/bridge

go 1.26.0

require (
	github.com/Xpl0itU/zarchive-go v0.0.0-20260514131953-b10800417fcf
	github.com/Xpl0itU/WiiUDownloader v0.0.0
	golang.org/x/crypto v0.57.0 // indirect
	golang.org/x/sync v0.23.0 // indirect
)

replace github.com/Xpl0itU/WiiUDownloader => ../..

replace github.com/Xpl0itU/zarchive-go => ./third_party/zarchive-go
