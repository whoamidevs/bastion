// Clicks the mouse in the window of a process: osascript -l JavaScript click.js
// <pid> <dx> <dy>, where dx and dy count from the middle of the window. WebKit
// does not show the buttons of a page to scripts, so they are found by place.
ObjC.import('CoreGraphics');
function run([pid, dx, dy]) {
  const p = Application('System Events').processes.whose({ unixId: Number(pid) })[0];
  p.frontmost = true;
  delay(0.3);
  const w = p.windows[0];
  const [x, y] = w.position();
  const [width, height] = w.size();
  const at = $.CGPointMake(x + width / 2 + Number(dx), y + height / 2 + Number(dy));
  for (const type of [$.kCGEventMouseMoved, $.kCGEventLeftMouseDown, $.kCGEventLeftMouseUp]) {
    $.CGEventPost($.kCGHIDEventTap, $.CGEventCreateMouseEvent(null, type, at, $.kCGMouseButtonLeft));
    delay(0.1);
  }
  return `clicked at ${at.x}, ${at.y} (window ${x}, ${y}, ${width} x ${height})`;
}
