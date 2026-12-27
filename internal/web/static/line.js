// The form in which the worker hands the lines of plastic to the view in 3D.

// Every line takes this many numbers: x, y and z of both ends, its width, its height, and the number of its filament,
// or REMOVED for what comes off after the print.
export const PARTS = 9;
export const REMOVED = -1;
