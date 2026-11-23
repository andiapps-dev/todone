// Going into a task starts at the top of what is there; coming back out of it lands where the person was in the level
// they came from, not at its top (swiping back after scrolling a long list used to throw them to the first task).

export class LevelScroll {
  private saved = new Map<string | null, number>();

  /** Remember how far down a level was when it was left. */
  leave(level: string | null, y: number): void {
    this.saved.set(level, y);
  }

  /** Where the page should be on arriving at a level: back where it was when returning to it from deeper, else the top. */
  arrive(level: string | null, cameBack: boolean): number {
    if (!cameBack) {
      this.saved.delete(level);
      return 0;
    }
    return this.saved.get(level) ?? 0;
  }
}
