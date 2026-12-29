import type { Component } from 'svelte';
import {
	Activity,
	Box,
	CalendarClock,
	FileSliders,
	Globe,
	Hammer,
	HardDrive,
	KeyRound,
	LayoutDashboard,
	ListChecks,
	Network,
	Package,
	ShieldCheck,
	Warehouse,
	Waypoints
} from '@lucide/svelte';

// The groups of the menu and of the overview: what is used every day first,
// then what few people need. "running" is no kind: it is what runs now,
// whatever made it.
export type Section = { key: string; label: string; items: string[] };

export const sections: Section[] = [
	{ key: 'day', label: 'infra.group.day', items: ['container', 'domain', 'job', 'volume', 'secret'] },
	{ key: 'reach', label: 'infra.group.reach', items: ['firewall', 'addresses', 'network', 'service'] },
	{ key: 'images', label: 'infra.group.images', items: ['image', 'build', 'registry', 'config'] },
	{ key: 'server', label: 'infra.group.server', items: ['running'] }
];

const icons: Record<string, Component> = {
	container: Box,
	job: CalendarClock,
	running: Activity,
	service: Waypoints,
	domain: Globe,
	firewall: ShieldCheck,
	addresses: ListChecks,
	network: Network,
	volume: HardDrive,
	secret: KeyRound,
	config: FileSliders,
	image: Package,
	build: Hammer,
	registry: Warehouse
};

/** The mark of the page that sums them all up. */
export const overviewIcon: Component = LayoutDashboard;
export const iconOf = (name: string): Component => icons[name] ?? Box;

/** The name of a menu item, and what it is for: dictionary keys. */
export const labelOf = (name: string): string => (name === 'running' ? 'infra.running' : `kind.${name}.plural`);
export const helpOf = (name: string): string => (name === 'running' ? 'infra.running.help' : `kind.${name}.help`);
