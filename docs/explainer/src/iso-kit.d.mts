type Flat = [number, number];
type Plane = [number, number];
type Point3 = [number, number, number];
type Plan = { x: number; y: number; w: number; d: number; r: number };
type Projection = { origin: Flat; scale: number; azimuth?: number; elevation?: number };
type Ticks = { minor: string; major: string };

export const ISO_CSS: string;
export function iso(point: Point3, projection: Projection): Flat;
export function pathOf(points: Flat[], closed?: boolean): string;
export function convexHull(points: Flat[]): Flat[];
export function extrude(
	ring: Plane[],
	z: number,
	height: number,
	projection: Projection,
	options?: { convex?: boolean; bevel?: number }
): { fill: string; outline: string; crease: string; top: string; shades: string[]; bevel?: string };
export function ringOf(plan: Plan, steps?: number): Plane[];
export function circleRing(cx: number, cy: number, radius: number, steps?: number): Plane[];
export function insetPlan(plan: Plan, by: number): Plan;
export function planOutline(plan: Plan, z: number, projection: Projection, steps?: number): string;
export function segment(from: Point3, to: Point3, projection: Projection): string;
export function ring(cx: number, cy: number, radius: number, z: number, projection: Projection, steps?: number): string;
export function corners(plan: Omit<Plan, "r">, inset?: number): Plane[];
export function knurl(cx: number, cy: number, radius: number, z0: number, z1: number, count: number, projection: Projection, inset?: number): string;
export function sideSeam(plan: Plan, z: number, projection: Projection, steps?: number): string;
export function topTicks(from: number, to: number, step: number, every: number, edge: number, z: number, lengths: [number, number], projection: Projection, axis?: "x" | "y"): Ticks;
export function haloOf(plan: Plan, z: number, height: number, projection: Projection): string;
export function axisVector(projection: Projection, by: Point3): Flat;
export function translateAlong(projection: Projection, by: Point3): string;
export function sideMatrix(at: Plane, z: number, projection: Projection, face: "left" | "right"): string;
