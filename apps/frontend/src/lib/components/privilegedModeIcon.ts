/**
 * Icon of privileged mode: a closed padlock while the additional permissions
 * are locked, an open one while they are available. Shields stay reserved for
 * roles and permissions.
 */
export function privilegedModeIcon(active: boolean): string {
  return active ? 'icon-[uil--unlock-alt]' : 'icon-[uil--lock-alt]';
}
