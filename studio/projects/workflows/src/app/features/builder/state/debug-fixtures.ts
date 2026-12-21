export type DebugValue = Record<string, unknown>;

export interface PinBinding {
  scope: string;
  occurrence: string;
  nodeId: string;
  input: string;
  fingerprint: string;
}

interface Pin extends PinBinding {
  expires: number;
  result: DebugValue;
  source: string;
}

// A single temporary pin belongs to the editor instance. Never attach it to a step.
export class DebugFixtures {
  private current?: Pin;

  public pin(binding: PinBinding, result: DebugValue, source: string, now = Date.now()): boolean {
    this.clear();
    if (
      !binding.scope ||
      !binding.fingerprint ||
      !binding.occurrence ||
      /\[(redacted|truncated|masked)\]|•{3,}|\*{3,}/i.test(JSON.stringify(result))
    )
      return false;
    this.current = {
      ...binding,
      result: structuredClone(result),
      source,
      expires: now + 15 * 60_000,
    };
    return true;
  }

  public source(scope: string, input: string, fingerprint: string): Pin | undefined {
    const pin = this.current;
    return pin && this.read({ ...pin, scope, input, fingerprint });
  }

  public read(binding: PinBinding): Pin | undefined {
    const pin = this.current;
    if (!pin) return;
    if (
      pin.expires <= Date.now() ||
      pin.scope !== binding.scope ||
      pin.occurrence !== binding.occurrence ||
      pin.nodeId !== binding.nodeId ||
      pin.input !== binding.input ||
      pin.fingerprint !== binding.fingerprint
    ) {
      this.clear();
      return;
    }
    return structuredClone(pin);
  }

  public clear(): void {
    this.current = undefined;
  }
}
