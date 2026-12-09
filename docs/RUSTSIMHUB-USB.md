# RustSimHub USB binding

Connect the RustSimHub stick by USB to the machine running NasSimHub. An administrator can open **SIM nodes → RustSimHub USB**, find the stick and select **Bind**. The administrator can explicitly replace another NAS's USB binding there. The stick does not prompt for approval or a code.

On a native Linux installation running the API as `nassimhub`, install `deploy/native/70-rustsimhub-usb.rules` in `/etc/udev/rules.d/` and reload the rules. An attached stick can be re-enumerated by reconnecting it. The rule grants access to the matching RustSimHub ACM function. The API also needs the corresponding Linux USB metadata visible in sysfs.

On fnOS, build `./cmd/rustsimhub-usb-bridge` for the host architecture. Install the binary as `/usr/local/libexec/nassimhub-rustsimhub-usb`, create the system user and group named `nassimhub-rustsimhub-usb`, and install the identically named service and udev rule from `deploy/fnos`. Enable and start the service, then add `deploy/fnos/compose.rustsimhub-usb.yml` to the existing Compose launch with `RUSTSIMHUB_USB_GID` set to the new host group's numeric ID. The API container's UID 10001 receives only the read-only Unix socket directory, with no USB device mapping or hardware capabilities. Reconnecting a stick lets the host enumerate it again without recreating the container. Native installations keep using their local USB driver.

The API reads and binds through the physical USB maintenance serial function. The NAS stores a private USB key alongside its database and records previously verified sticks as offline when unplugged. A device appears bound and online only after a fresh signed read confirms the binding and current SIM status. If a bind response is lost, refresh the list to check the current binding.

USB binding is independent of existing Bluetooth profiles, the legacy node connection, and the stick's administrator account. This connection currently exposes a verified binding and live SIM status. Calls, messages and audio over this USB integration require their own product entry points and acceptance.
