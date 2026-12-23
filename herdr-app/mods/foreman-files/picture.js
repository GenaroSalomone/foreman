// An image the Files panel can draw. The app draws images only from inside its own folder
// (~/.config/herdr-app), so a picture elsewhere on this machine is copied into its
// `cache/foreman-files` folder, named by its content, and drawn from there.
// Files only: the viewer pane is not changed.
import { ext, imageSrc, isImage } from "./filekind.js";

export const CACHE_DIR = "cache/foreman-files"; // under the app home
export const MAX_BYTES = 20 * 1024 * 1024; // a larger image is not copied: it is shown like any other file
export const KEEP_DAYS = 30; // a copy not opened for this long is removed when another image is copied

// One shell run: name the image by its content (POSIX cksum: CRC and byte count), copy it unless that
// copy is already there, print the copy's name. An edited image is a new name, so it is a new picture;
// an unchanged one is never copied twice. Paths come in as positional arguments, never spliced in.
export const SCRIPT = `
src="$1"; dir="$2"; ext="$3"; max="$4"; keep="$5"
[ -f "$src" ] || { echo "not a file" >&2; exit 3; }
size=$(wc -c < "$src" | tr -d ' ') || exit 4
[ "$size" -le "$max" ] || { echo "larger than $max bytes" >&2; exit 5; }
sum=$(cksum < "$src") || exit 4
name="$(printf '%s' "$sum" | tr ' ' '-').$ext"
mkdir -p "$dir" || exit 6
if [ -s "$dir/$name" ]; then
  touch "$dir/$name"
else
  find "$dir" -type f -name '[0-9]*-[0-9]*.*' -mtime +"$keep" -exec rm -f {} + 2>/dev/null
  cp "$src" "$dir/.$name.$$" && mv "$dir/.$name.$$" "$dir/$name" || { rm -f "$dir/.$name.$$"; exit 6; }
fi
printf '%s' "$name"
`;

/**
 * Where the app can draw `path` from, as `image()` takes it (relative to the app home), or null when it
 * cannot: not an image, on another machine (`on`), larger than MAX_BYTES, gone, or no `sh` to copy it
 * with. An image already inside the app's folder is drawn where it is. `io` is the app's { exec, appHome }.
 */
export async function pictureSrc(io, path, on) {
  if (on || !isImage(path)) return null;
  const home = String(io.appHome()).replace(/\/+$/, "");
  const inside = imageSrc(path, home);
  if (inside !== null) return inside;
  const r = await io.exec("sh", ["-c", SCRIPT, "sh", path, `${home}/${CACHE_DIR}`, ext(path), String(MAX_BYTES), String(KEEP_DAYS)]).catch(() => null);
  const name = r?.code === 0 ? String(r.stdout).trim() : "";
  return /^\d+-\d+\.[a-z0-9]+$/.test(name) ? `${CACHE_DIR}/${name}` : null;
}
