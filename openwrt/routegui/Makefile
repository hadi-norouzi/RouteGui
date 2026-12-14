include $(TOPDIR)/rules.mk

PKG_NAME:=routegui
PKG_VERSION:=0.1.0
PKG_RELEASE:=1
PKG_BUILD_DIR:=$(BUILD_DIR)/$(PKG_NAME)

ROUTEGUI_SOURCE_DIR?=$(CURDIR)/../..

include $(INCLUDE_DIR)/package.mk

define Package/routegui
  SECTION:=net
  CATEGORY:=Network
  SUBMENU:=Routing and Redirection
  TITLE:=RouteGUI Linux network management panel
  DEPENDS:=+ip-full
endef

define Package/routegui/description
 Standalone web panel for Linux routes, policy rules, and network interfaces.
endef

define Build/Prepare
	mkdir -p $(PKG_BUILD_DIR)/server $(PKG_BUILD_DIR)/frontend/public
	$(CP) $(ROUTEGUI_SOURCE_DIR)/server/*.go $(PKG_BUILD_DIR)/server/
	$(CP) $(ROUTEGUI_SOURCE_DIR)/server/go.mod $(PKG_BUILD_DIR)/server/
	$(CP) $(ROUTEGUI_SOURCE_DIR)/frontend/public/* $(PKG_BUILD_DIR)/frontend/public/
endef

define Build/Compile
	cd $(PKG_BUILD_DIR)/server && CGO_ENABLED=0 GOOS=linux GOARCH=$(GOARCH) GOARM=$(GOARM) \
		go build -buildvcs=false -trimpath \
		-ldflags="-s -w -X main.defaultFrontend=/usr/share/routegui" \
		-o $(PKG_BUILD_DIR)/routegui .
endef

define Package/routegui/install
	$(INSTALL_DIR) $(1)/usr/bin $(1)/usr/share/routegui
	$(INSTALL_BIN) $(PKG_BUILD_DIR)/routegui $(1)/usr/bin/routegui
	$(INSTALL_DATA) $(PKG_BUILD_DIR)/frontend/public/index.html $(1)/usr/share/routegui/
	$(INSTALL_DATA) $(PKG_BUILD_DIR)/frontend/public/app.js $(1)/usr/share/routegui/
	$(INSTALL_DATA) $(PKG_BUILD_DIR)/frontend/public/style.css $(1)/usr/share/routegui/
endef

$(eval $(call BuildPackage,routegui))
