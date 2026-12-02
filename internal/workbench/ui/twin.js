// A take pair has two independent clocks. A position is only meaningful as
// a fraction through one corresponding note, so that fraction is what carries
// across. A rest or an omission has no partner note; the player reports that
// plainly instead of inventing a position. Neither recording is stretched.
export function twin({ media, pairs, onChange, onGap }) {
  let active = 0;
  const current = () => media[active];
  const emit = () => onChange?.(active, current().currentTime);
  function seek(time) {
    const audio = current();
    const end = Number.isFinite(audio.duration) ? audio.duration : time;
    if (Number.isFinite(end)) audio.currentTime = Math.max(0, Math.min(time, end));
    emit();
  }
  function pairAt(which, time) {
    for (const pair of pairs) {
      if (time >= pair[which].start && time <= pair[which].end) return pair;
    }
    return null;
  }
  function counterpart(time) {
    const pair = pairAt(active, time);
    if (!pair) return null;
    const own = pair[active], other = pair[1 - active];
    const ratio = (time - own.start) / Math.max(1e-6, own.end - own.start);
    return { take: 1 - active, time: other.start + ratio * (other.end - other.start) };
  }
  return {
    emit,
    seek,
    activate(which) {
      if (which === active) return;
      active = which;
      emit();
    },
    switchTo(which, time) {
      active = which;
      seek(time);
    },
    swap() {
      const target = counterpart(current().currentTime);
      if (!target) {
        onGap?.(active, '此处是休止或漏奏的音，没有对应位置');
        emit();
        return false;
      }
      const playing = !current().paused;
      current().pause();
      active = target.take;
      seek(target.time);
      if (playing) current().play().catch(() => {});
      emit();
      return true;
    },
    play() {
      current().play().catch(() => {});
    },
    pause() {
      current().pause();
    },
    get index() {
      return active;
    },
    get time() {
      return current().currentTime;
    }
  };
}
