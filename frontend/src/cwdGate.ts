// Arbitrates file-pane navigation against delayed PTY prompt events. A user
// request owns the path until its listing resolves and its cd is acknowledged.
export class CWDGate {
  private listing = false
  private target: string | null = null
  private navigation = 0
  get current(): number { return this.navigation }
  begin(): number { this.listing = true; this.target = null; return ++this.navigation }
  resolve(path: string, previous: string): void { this.listing = false; this.target = path === previous ? null : path }
  clear(navigation?: number): boolean {
    if (navigation !== undefined && navigation !== this.navigation) return false
    this.listing = false; this.target = null
    return true
  }
  accept(path: string, navigation?: number): boolean {
    if ((navigation !== undefined && navigation !== this.navigation) || this.listing || (this.target !== null && path !== this.target)) return false
    this.target = null
    return true
  }
}
