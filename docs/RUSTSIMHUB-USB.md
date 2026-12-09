# RustSimHub USB binding

Connect the RustSimHub stick by USB to the machine running NasSimHub. An administrator can open **SIM nodes → RustSimHub USB**, find the stick and select **Bind**. The administrator can explicitly replace another NAS's USB binding there. The stick does not prompt for approval or a code.

On a native Linux installation running the API as `nassimhub`, install `deploy/native/70-rustsimhub-usb.rules` in `/etc/udev/rules.d/` and reload the rules. An attached stick can be re-enumerated by reconnecting it. The rule grants access to the matching RustSimHub ACM function. The API also needs the corresponding Linux USB metadata visible in sysfs.

The API reads and binds through the physical USB maintenance serial function. The NAS stores a private USB key alongside its database and records previously verified sticks as offline when unplugged. A device appears bound and online only after a fresh signed read confirms the binding and current SIM status. If a bind response is lost, refresh the list to check the current binding.

USB binding is independent of existing Bluetooth profiles, the legacy node connection, and the stick's administrator account. This connection currently exposes a verified binding and live SIM status. Calls, messages and audio over this USB integration require their own product entry points and acceptance.
