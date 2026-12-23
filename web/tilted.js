// Reading of tilted Aztec codes. Html5Qrcode finds them only when they are tilted by less than
// about 7 degrees, so frames of the camera which it could not read are tried again turned, each
// by another angle. A quarter of a turn is enough, because the rest looks the same to it.
// Steps by the golden ratio spread the angles evenly and never repeat them.

const MAX_SIZE = 720; // of the picture, in pixels; more would be slow
const STEP = 0.618034; // of a quarter of a turn

// needsTurning says if the browser cannot read Aztec codes itself, which works at any angle.
export async function needsTurning() {
  try {
    return !(await BarcodeDetector.getSupportedFormats()).includes("aztec");
  } catch {
    return true;
  }
}

// tiltedReader returns a function which looks for a code in a frame of the video, and returns its
// text or null. The element with the id is used by the library and can be hidden.
export function tiltedReader(id) {
  const reader = new Html5Qrcode(id, {
    formatsToSupport: [Html5QrcodeSupportedFormats.AZTEC],
    useBarCodeDetectorIfSupported: false,
    verbose: false,
  });
  const canvas = document.createElement("canvas");
  const context = canvas.getContext("2d");
  let turn = 0;
  let busy = false;
  return async (video, width = video.videoWidth, height = video.videoHeight) => {
    if (busy || !width) return null;
    busy = true;
    try {
      turn = (turn + STEP) % 1;
      const size = Math.min(width, height, MAX_SIZE);
      const scale = size / Math.min(width, height);
      canvas.width = canvas.height = size; // also clears it
      context.translate(size / 2, size / 2);
      context.rotate((turn * Math.PI) / 2);
      context.scale(scale, scale);
      context.drawImage(video, -width / 2, -height / 2);
      const blob = await new Promise((resolve) => canvas.toBlob(resolve));
      return await reader.scanFile(new File([blob], "frame.png", { type: "image/png" }), false);
    } catch {
      return null; // no code in this frame
    } finally {
      busy = false;
    }
  };
}
