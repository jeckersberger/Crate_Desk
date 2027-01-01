/** Eine Netzadresse ohne HTTPS, die der Testbrowser auf diesen Rechner umleitet. localhost selbst gilt als sicher. */
export const networkHost = '192.0.2.10'
export const networkBrowser = { args: [`--host-resolver-rules=MAP ${networkHost} localhost`] }
