import {
  ArrowLeft as ArrowLeftNode,
  ArrowUp as ArrowUpNode,
  Bell as BellNode,
  Check as CheckNode,
  Code as CodeNode,
  Copy as CopyNode,
  CornerUpLeft as CornerUpLeftNode,
  ExternalLink as ExternalLinkNode,
  Feather as FeatherNode,
  Globe as GlobeNode,
  Heart as HeartNode,
  Home as HomeNode,
  ImagePlus as ImagePlusNode,
  KeyRound as KeyRoundNode,
  Keyboard as KeyboardNode,
  LoaderCircle as Loader2Node,
  Lock as LockNode,
  LogOut as LogOutNode,
  MessageCircle as MessageCircleNode,
  Monitor as MonitorNode,
  Moon as MoonNode,
  Play as PlayNode,
  Plus as PlusNode,
  QrCode as QrCodeNode,
  RefreshCw as RefreshCwNode,
  Repeat2 as Repeat2Node,
  Save as SaveNode,
  Settings as SettingsNode,
  Smartphone as SmartphoneNode,
  Sun as SunNode,
  Trash2 as Trash2Node,
  User as UserNode,
  UserCheck as UserCheckNode,
  UserPlus as UserPlusNode,
  Volume2 as Volume2Node,
  VolumeX as VolumeXNode,
  X as XNode,
  type IconNode,
} from 'lucide';
import { For } from 'solid-js';

export interface IconProps {
  size?: number | string;
  class?: string;
  fill?: string;
  strokeWidth?: number | string;
}

function renderSvgChild(tag: string, attrs: Record<string, string | number | undefined>) {
  switch (tag) {
    case 'path':
      return <path {...attrs} />;
    case 'circle':
      return <circle {...attrs} />;
    case 'rect':
      return <rect {...attrs} />;
    case 'line':
      return <line {...attrs} />;
    case 'polyline':
      return <polyline {...attrs} />;
    case 'polygon':
      return <polygon {...attrs} />;
    case 'ellipse':
      return <ellipse {...attrs} />;
    default:
      return null;
  }
}

function createIcon(iconNode: IconNode) {
  return function LucideIcon(props: IconProps) {
    const size = () => props.size ?? 24;
    return (
      <svg
        xmlns="http://www.w3.org/2000/svg"
        width={size()}
        height={size()}
        viewBox="0 0 24 24"
        fill={props.fill ?? 'none'}
        stroke="currentColor"
        stroke-width={props.strokeWidth ?? 2}
        stroke-linecap="round"
        stroke-linejoin="round"
        class={props.class}
        aria-hidden="true"
      >
        <For each={iconNode}>{([tag, attrs]) => renderSvgChild(tag, attrs)}</For>
      </svg>
    );
  };
}

export const ArrowLeft = createIcon(ArrowLeftNode);
export const ArrowUp = createIcon(ArrowUpNode);
export const Bell = createIcon(BellNode);
export const Check = createIcon(CheckNode);
export const Code = createIcon(CodeNode);
export const Copy = createIcon(CopyNode);
export const CornerUpLeft = createIcon(CornerUpLeftNode);
export const ExternalLink = createIcon(ExternalLinkNode);
export const Feather = createIcon(FeatherNode);
export const Globe = createIcon(GlobeNode);
export const Heart = createIcon(HeartNode);
export const Home = createIcon(HomeNode);
export const ImagePlus = createIcon(ImagePlusNode);
export const KeyRound = createIcon(KeyRoundNode);
export const Keyboard = createIcon(KeyboardNode);
export const Loader2 = createIcon(Loader2Node);
export const Lock = createIcon(LockNode);
export const LogOut = createIcon(LogOutNode);
export const MessageCircle = createIcon(MessageCircleNode);
export const Monitor = createIcon(MonitorNode);
export const Moon = createIcon(MoonNode);
export const Play = createIcon(PlayNode);
export const Plus = createIcon(PlusNode);
export const QrCode = createIcon(QrCodeNode);
export const RefreshCw = createIcon(RefreshCwNode);
export const Repeat2 = createIcon(Repeat2Node);
export const Save = createIcon(SaveNode);
export const Settings = createIcon(SettingsNode);
export const Smartphone = createIcon(SmartphoneNode);
export const Sun = createIcon(SunNode);
export const Trash2 = createIcon(Trash2Node);
export const User = createIcon(UserNode);
export const UserCheck = createIcon(UserCheckNode);
export const UserPlus = createIcon(UserPlusNode);
export const Volume2 = createIcon(Volume2Node);
export const VolumeX = createIcon(VolumeXNode);
export const X = createIcon(XNode);
