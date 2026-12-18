import type { BaseLayoutProps } from 'fumadocs-ui/layouts/shared';
import { appName, gitConfig } from './shared';

const logoURL = 'https://github.com/user-attachments/assets/ab316a38-d654-4f8d-9bbc-73e657e57cb3';

export function baseOptions(): BaseLayoutProps {
  return {
    nav: {
      title: (
        <span className="flex items-center gap-2">
          <img src={logoURL} alt="" width={28} height={28} className="size-7 object-contain" />
          <span>{appName}</span>
        </span>
      ),
    },
    githubUrl: `https://github.com/${gitConfig.user}/${gitConfig.repo}`,
  };
}
