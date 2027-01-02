import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { render } from "@/test/test-utils";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { expect, it } from "vitest";

// A menu whose item opens a dialog, built like the ones in the app.
function MenuWithDialog({ modal }: { modal: boolean }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <DropdownMenu modal={modal}>
        <DropdownMenuTrigger asChild>
          <Button>Open menu</Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => setOpen(true)}>
            Remove
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogTitle>Are you sure?</DialogTitle>
          <DialogDescription>This cannot be undone.</DialogDescription>
          <DialogClose>Cancel</DialogClose>
        </DialogContent>
      </Dialog>
    </>
  );
}

// Someone who uses the keyboard must be able to go on where they were. The menu item that opened
// the dialog is gone when the dialog closes, so the focus goes to the menu's button. The app has
// menus that block the page behind them (modal) and one that doesn't.
it.each([true, false])(
  "returns the focus to the menu's button (modal menu: %s)",
  async (modal) => {
    const user = userEvent.setup();
    render(<MenuWithDialog modal={modal} />);
    const menuButton = screen.getByRole("button", { name: "Open menu" });

    // Twice, because each opening must find its way back.
    for (const closeKeys of ["{Escape}", "{Enter}"]) {
      // Open the menu and choose its only item with the keyboard.
      menuButton.focus();
      await user.keyboard("{Enter}");
      await screen.findByRole("menuitem", { name: "Remove" });
      await user.keyboard("{Enter}");

      // The dialog has the focus while it is open, on its first button.
      const cancel = await screen.findByRole("button", { name: "Cancel" });
      await waitFor(() => expect(cancel).toHaveFocus());

      // Escape closes the dialog, and so does Enter on Cancel.
      await user.keyboard(closeKeys);
      await waitFor(() => expect(menuButton).toHaveFocus());
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    }
  },
);
