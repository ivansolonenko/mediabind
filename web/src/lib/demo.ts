/** True in the build published as a demo (vite --mode demo), which has no server. */
export const isDemo = (): boolean => import.meta.env.MODE === 'demo';
