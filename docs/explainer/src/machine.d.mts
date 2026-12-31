/** x and y on the page, before the camera. */
type Point = [number, number];
type System = { id: string };

export const FRONT: Point[];
export const FOUND_BOX: Point[];
export const LOADED: Point[];
export const PORTS: Point[];
export const WEBSITE: Point[];
export const WHOLE: Point[];
export const SYSTEMS: System[];
export function block(x0: number, x1: number, y0: number, y1: number, z0: number, z1: number): Point[];
export function systems(from: number, to: number): Point[];
export function both(n: number): number;
export function drawMachine(svg: SVGSVGElement, options?: { whole?: boolean }): (t: number) => void;
