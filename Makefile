VERSION ?= 0.1.0
RELEASE ?= 1
MAINTAINER ?= RouteGUI contributors <routegui@example.invalid>
export MAINTAINER

OUT := $(CURDIR)/dist
WORK := $(CURDIR)/build
STAGE := $(WORK)/root
RPMTOP := $(WORK)/rpmbuild
ARCHES := x86_64 aarch64
GOARCH_x86_64 := amd64
GOARCH_aarch64 := arm64

.PHONY: deps packages rpm deb stage rpm-x86_64 rpm-aarch64 deb-x86_64 deb-aarch64
packages: rpm deb

deps:
	@if command -v dnf >/dev/null 2>&1; then \
		sudo dnf install -y golang make tar rpm-build dpkg; \
	elif command -v apt-get >/dev/null 2>&1; then \
		sudo apt-get update && sudo apt-get install -y golang-go make tar rpm dpkg-dev; \
	elif command -v apk >/dev/null 2>&1; then \
		sudo apk add go make tar rpm dpkg; \
	elif command -v pacman >/dev/null 2>&1; then \
		sudo pacman -Sy --needed --noconfirm go make tar rpm-tools dpkg; \
	else \
		echo "Unsupported package manager. Install Go, GNU Make, tar, RPM tools, and dpkg tools manually." >&2; \
		exit 1; \
	fi

stage-%:
	mkdir -p "$(WORK)/$*/usr/bin" "$(WORK)/$*/usr/share/routegui"
	cd server && CGO_ENABLED=0 GOOS=linux GOARCH=$(GOARCH_$*) go build -buildvcs=false -trimpath \
		-ldflags="-s -w -X main.defaultFrontend=/usr/share/routegui" -o "$(WORK)/$*/usr/bin/routegui" .
	install -m 0644 frontend/public/index.html frontend/public/app.js frontend/public/style.css "$(WORK)/$*/usr/share/routegui/"

rpm: $(addprefix rpm-,$(ARCHES))
$(addprefix rpm-,$(ARCHES)): rpm-%: stage-%
	mkdir -p "$(RPMTOP)-$*/SOURCES" "$(OUT)"
	tar -C "$(WORK)/$*" -czf "$(RPMTOP)-$*/SOURCES/routegui.tar.gz" usr
	rpmbuild --target "$*" -bb --define "_topdir $(RPMTOP)-$*" --define "_rpmdir $(OUT)" \
		--define '_rpmfilename %%{NAME}-%%{VERSION}-%%{RELEASE}.%%{ARCH}.rpm' \
		--define "pkg_version $(VERSION)" --define "pkg_release $(RELEASE)" packaging/routegui.spec

deb: $(addprefix deb-,$(ARCHES))
$(addprefix deb-,$(ARCHES)): deb-%: stage-%
	rm -rf "$(WORK)/deb-$*"
	mkdir -p "$(WORK)/deb-$*/DEBIAN" "$(OUT)"
	cp -a "$(WORK)/$*/usr" "$(WORK)/deb-$*/"
	{ echo 'Package: routegui'; echo 'Version: $(VERSION)-$(RELEASE)'; \
	  echo "Architecture: $$(case '$*' in x86_64) echo amd64;; aarch64) echo arm64;; esac)"; echo "Maintainer: $$MAINTAINER"; \
	  echo 'Depends: iproute2'; echo 'Section: net'; echo 'Priority: optional'; \
	  echo 'Description: Web panel for Linux routes, policy rules and firewall ports'; \
	} > "$(WORK)/deb-$*/DEBIAN/control"
	dpkg-deb --root-owner-group --build "$(WORK)/deb-$*" "$(OUT)/"
