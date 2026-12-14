VERSION ?= 0.1.0
RELEASE ?= 1
MAINTAINER ?= RouteGUI contributors <routegui@example.invalid>
export MAINTAINER

OUT := $(CURDIR)/dist
WORK := $(CURDIR)/build
STAGE := $(WORK)/root
RPMTOP := $(WORK)/rpmbuild
HOST_ARCH := $(shell go env GOHOSTARCH)

.PHONY: packages rpm deb stage
packages: rpm deb

stage:
	mkdir -p "$(STAGE)/usr/bin" "$(STAGE)/usr/share/routegui"
	cd server && CGO_ENABLED=0 GOOS=linux GOARCH=$(HOST_ARCH) go build -buildvcs=false -trimpath \
		-ldflags="-s -w -X main.defaultFrontend=/usr/share/routegui" -o "$(STAGE)/usr/bin/routegui" .
	install -m 0644 frontend/public/index.html frontend/public/app.js frontend/public/style.css "$(STAGE)/usr/share/routegui/"

rpm: stage
	mkdir -p "$(RPMTOP)/SOURCES" "$(OUT)"
	tar -C "$(STAGE)" -czf "$(RPMTOP)/SOURCES/routegui.tar.gz" usr
	rpmbuild -bb --define "_topdir $(RPMTOP)" --define "_rpmdir $(OUT)" \
		--define '_rpmfilename %%{NAME}-%%{VERSION}-%%{RELEASE}.%%{ARCH}.rpm' \
		--define "pkg_version $(VERSION)" --define "pkg_release $(RELEASE)" packaging/routegui.spec

deb: stage
	mkdir -p "$(WORK)/deb/DEBIAN" "$(OUT)"
	cp -a "$(STAGE)/usr" "$(WORK)/deb/"
	{ echo 'Package: routegui'; echo 'Version: $(VERSION)-$(RELEASE)'; \
	  echo "Architecture: $$(dpkg --print-architecture)"; echo "Maintainer: $$MAINTAINER"; \
	  echo 'Depends: iproute2'; echo 'Section: net'; echo 'Priority: optional'; \
	  echo 'Description: Web panel for Linux routes, policy rules and firewall ports'; \
	} > "$(WORK)/deb/DEBIAN/control"
	dpkg-deb --root-owner-group --build "$(WORK)/deb" "$(OUT)/"
