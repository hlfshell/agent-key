"""USB configuration for the NeoKey Trinkey M0. Takes effect at power-up."""
import usb_cdc
import usb_hid
import usb_midi

usb_hid.disable()
usb_midi.disable()
usb_cdc.enable(console=False, data=True)
# CircuitPython's default mass storage interface keeps CIRCUITPY editable.
