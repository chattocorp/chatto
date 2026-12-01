// The live demos of the design-system tour, by the name in their address.
import type { Component } from 'svelte';
import Actions from './Actions.svelte';
import Colours from './Colours.svelte';
import Containers from './Containers.svelte';
import Depth from './Depth.svelte';
import Forms from './Forms.svelte';
import Status from './Status.svelte';
import Surfaces from './Surfaces.svelte';

export const DEMOS: Record<string, Component> = {
  surfaces: Surfaces,
  colours: Colours,
  actions: Actions,
  forms: Forms,
  status: Status,
  containers: Containers,
  depth: Depth
};
