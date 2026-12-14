import Inventory, { type InventoryProps } from '../components/Inventory';

export default function Dashboard(props: InventoryProps) {
    return <Inventory {...props} />;
}
