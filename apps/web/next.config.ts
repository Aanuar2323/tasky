import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  ...(process.env.TASKY_LAB_BUILD_INTEGRACION === "1"
    ? { distDir: ".next-integracion" }
    : { output: "standalone" }),
  ...(process.env.TASKY_LAB_CUENTA === "1" && {
    logging: { serverFunctions: false, incomingRequests: { ignore: [/\/laboratorio\/cuenta\/confirmar/] } },
  }),
};

export default nextConfig;
