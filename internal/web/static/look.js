// The look this device was set to: light, dark, or nothing to follow the device. It runs before the page is drawn, so
// nothing flashes in the wrong colours.
document.documentElement.style.colorScheme = localStorage.getItem("look") ?? "";
