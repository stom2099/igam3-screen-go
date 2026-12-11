BIN := igam3-screen-go

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BIN) .

preview: build
	./$(BIN) -png preview.png

install: build
	install -Dm755 $(BIN) $(HOME)/.local/bin/$(BIN)
	install -Dm644 igam3-screen-go.service $(HOME)/.config/systemd/user/igam3-screen-go.service
	systemctl --user daemon-reload
	@echo "Stop the Python service first, then: systemctl --user enable --now igam3-screen-go"

.PHONY: build preview install
