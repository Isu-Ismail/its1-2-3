#!/usr/bin/env bash
set -e

echo "=================================================="
echo "         ctrlv Linux Automated Installer          "
echo "=================================================="
echo ""

# 1. Move binary to global PATH (/usr/local/bin/ctrlv)
if [ -f "./ctrlv_linux" ]; then
    sudo mv ./ctrlv_linux /usr/local/bin/ctrlv
elif [ -f "./ctrlv" ]; then
    sudo mv ./ctrlv /usr/local/bin/ctrlv
elif [ -f "main.go" ]; then
    go build -o ctrlv main.go
    sudo mv ./ctrlv /usr/local/bin/ctrlv
fi

sudo chmod +x /usr/local/bin/ctrlv
echo "✓ Installed ctrlv to /usr/local/bin/ctrlv"

# 2. Run internal GNOME keybinding & sound setup
/usr/local/bin/ctrlv setup

echo ""
echo "=================================================="
echo " ✓ Installation & Setup Successful!"
echo " Hotkeys are handled by the ctrlv daemon (needs an Xorg session):"
echo " S stack screenshot | X send | D delete stack | Z replay | Q overlay"
echo "=================================================="
